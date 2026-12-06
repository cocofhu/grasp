package services

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/diagnostics"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/sandbox"
	"gorm.io/gorm"
)

type diagnosticExport struct {
	*diagnosticArchive
	session       models.SoloSession
	live          *soloDiagnosticLive
	queue         []diagnosticQueueEntry
	legacyRunIDs  []string
	providers     map[uint][]diagnosticProvider
	pendingMCP    map[string]diagnosticLine
	lastLifecycle diagnosticLine
	lastModel     *models.ChatExecution
	latest        diagnosticLine
	latestError   diagnosticLine
	latestRetry   diagnosticLine
	lastTurn      diagnosticLine
	dropped       uint64
}

func newDiagnosticExport(z *diagnostics.Zip, session models.SoloSession, cutoff time.Time, include bool, live *soloDiagnosticLive) *diagnosticExport {
	a := &diagnosticExport{diagnosticArchive: newDiagnosticArchive(z, diagnosticOwner{models.DiagnosticOwnerSolo, session.ID}, cutoff, include, diagnosticSources), session: session, live: live,
		providers: make(map[uint][]diagnosticProvider), pendingMCP: make(map[string]diagnosticLine)}
	a.onLine = a.observeSoloLine
	return a
}

func (a *diagnosticExport) observeSoloLine(line diagnosticLine) {
	if !line.At.Before(a.latest.At) {
		a.latest = line
	}
	if (line.Level == "error" || line.Level == "fatal" || line.Status == "failed" || strings.HasSuffix(line.Kind, ".failed")) && !line.At.Before(a.latestError.At) {
		a.latestError = line
	}
	if strings.Contains(line.Kind, "retry") && !line.At.Before(a.latestRetry.At) {
		a.latestRetry = line
	}
	if a.live != nil && line.TurnID == a.live.TurnID && !line.At.Before(a.lastTurn.At) && line.Kind != "queue.state" {
		a.lastTurn = line
	}
	if (line.Source == "gateway.events" || strings.HasPrefix(line.Kind, "sandbox.")) && line.Status != "" &&
		line.SandboxID == a.session.SandboxID && !line.At.Before(a.lastLifecycle.At) {
		a.lastLifecycle = line
	}
	if line.Kind == "mcp.start" {
		a.pendingMCP[line.OpID] = line
	} else if line.Kind == "mcp.end" {
		delete(a.pendingMCP, line.OpID)
	}
}

func (a *diagnosticExport) collect(tx *gorm.DB) error {
	var current models.SoloSession
	if err := tx.Take(&current, "id = ? AND user_id = ?", a.session.ID, a.session.UserID).Error; err != nil {
		return err
	}
	var err error
	a.instances, err = readDiagnosticInstances(tx, a.session)
	if err != nil {
		return err
	}
	a.instances = slices.DeleteFunc(a.instances, func(instance models.DiagnosticSandbox) bool { return instance.OpenedAt.After(a.cutoff) })
	for i := range a.instances {
		instance := &a.instances[i]
		if instance.EndedAt != nil && instance.EndedAt.After(a.cutoff) {
			instance.EndedAt = nil
		}
		if instance.LastRuntimeAt != nil && instance.LastRuntimeAt.After(a.cutoff) {
			instance.LastRuntimeAt = nil
		}
		if instance.UnavailableAt != nil && instance.UnavailableAt.After(a.cutoff) {
			instance.UnavailableAt = nil
		}
	}
	for _, id := range diagnosticSources {
		coverage := diagnosticCoverage(a.instances, id)
		*a.sources[id] = coverage
	}
	if err := a.addMetadata(); err != nil {
		return err
	}
	wireInstances := make([]soloDiagnosticInstance, 0, len(a.instances))
	for _, instance := range a.instances {
		wireInstances = append(wireInstances, soloDiagnosticInstance{instance, instance.OwnerID})
	}
	instances, err := json.Marshal(wireInstances)
	if err != nil {
		return err
	}
	if err := a.add("sandbox/instances.json", "", instances, len(a.instances), time.Time{}, time.Time{}); err != nil {
		return err
	}
	if a.live != nil {
		if err := a.writeFrames("live-"+diagnostics.ID(a.live.TurnID), a.live.TurnID, a.live.SandboxID, a.live.Events, &a.live.Trace, a.cutoff); err != nil {
			return err
		}
	}
	a.complete = true
	for _, part := range []struct {
		read func(*gorm.DB) error
		ids  []string
	}{
		{a.collectMessages, []string{"session.messages", "agent.acp"}},
		{a.collectPlatform, []string{"platform.trace", "server.log", "gateway.events", "mcp.activity"}},
		{a.collectSandboxLogs, []string{"sandbox.runtime_log", "sandbox.container_log"}},
		{a.discoverLegacyRuns, []string{"sandbox.container_log", "mcp.audit"}},
		{a.collectMCP, []string{"mcp.audit"}},
		{a.collectLegacyDiagnostics, []string{"sandbox.container_log"}},
	} {
		if err := readDiagnosticPart(tx, part.read); err != nil {
			a.complete = false
			var archiveErr diagnosticArchiveError
			if errors.As(err, &archiveErr) || tx.Statement.Context.Err() != nil {
				return err
			}
			for _, id := range part.ids {
				state := a.sources[id]
				state.Status, state.Reason = "failed", "read_failed"
				if state.Records > 0 {
					state.Status = "partial"
				}
			}
		}
	}
	return nil
}

// PostgreSQL aborts a transaction after a query error. A savepoint keeps
// a missing optional source from invalidating the rest of the read snapshot.
func readDiagnosticPart(tx *gorm.DB, read func(*gorm.DB) error) error {
	if tx.Name() == "postgres" {
		return tx.Transaction(read)
	}
	return read(tx)
}

func (a *diagnosticExport) addMetadata() error {
	entries := []struct {
		path  string
		value any
	}{
		{"session/session.json", map[string]any{
			"id": a.session.ID, "status": a.session.Status, "createdAt": a.session.CreatedAt,
			"restarts": a.session.Restarts, "sandboxId": a.session.SandboxID, "agent": diagnostics.ID(a.session.AgentName),
		}},
		{"session/queue.json", a.queue},
	}
	if a.live != nil {
		item := map[string]any{
			"turnId": a.live.TurnID, "phase": a.live.Phase, "status": a.live.Status, "sandboxId": a.live.SandboxID,
			"execution": projectDiagnosticExecution(a.live.Execution), "startedAt": a.live.Trace.StartedAt,
		}
		if a.include && a.live.Trace.ContentReady {
			item["input"], item["reply"] = a.live.Trace.Input, a.live.Trace.Reply
		} else if a.include {
			a.sources["session.messages"].Status, a.sources["session.messages"].Reason = "partial", "unverified_content"
		}
		entries = append(entries, struct {
			path  string
			value any
		}{"session/live-turn.json", item})
	}
	for _, entry := range entries {
		body, err := json.Marshal(entry.value)
		if err != nil {
			return err
		}
		if err := a.add(entry.path, "", body, 1, time.Time{}, time.Time{}); err != nil {
			return err
		}
	}
	return nil
}

func projectDiagnosticExecution(value *models.ChatExecution) *models.ChatExecution {
	if value == nil {
		return nil
	}
	out := *value
	out.AgentName, out.Backend = diagnostics.ID(out.AgentName), diagnostics.ID(out.Backend)
	out.ConfigurationID, out.ModelID = diagnostics.ID(out.ConfigurationID), diagnostics.ID(out.ModelID)
	out.ReasoningEffort, out.ServiceTier = diagnostics.ID(out.ReasoningEffort), diagnostics.ID(out.ServiceTier)
	return &out
}

func projectDiagnosticUsage(value models.TokenUsageByModel) models.TokenUsageByModel {
	result := make(models.TokenUsageByModel)
	for id, usage := range value {
		key := diagnostics.ID(id)
		if key == "" || !usage.AsTokenUsage().Valid() {
			continue
		}
		switch usage.Source {
		case models.TokenUsageSourceUpstream, models.TokenUsageSourceBridge, models.TokenUsageSourceUnknown:
		default:
			usage.Source = ""
		}
		result[key] = usage
	}
	return result
}

func (a *diagnosticExport) collectMessages(tx *gorm.DB) error {
	var buf bytes.Buffer
	var from, to time.Time
	count := 0
	db := tx.Where("session_id = ?", a.session.ID).
		Select("id", "turn_id", "role", "status", "created_at", "duration_ms", "execution", "usage", "usage_by_model", "diagnostic", "events")
	err := pageDiagnosticRows(db, "created_at", a.cutoff, 8,
		func(m models.SoloMessage) (time.Time, any) { return m.CreatedAt, m.ID },
		func(m models.SoloMessage) error {
			if a.live != nil && m.Role == "assistant" && (m.TurnID == a.live.TurnID || m.ID == "reply:"+a.live.TurnID) {
				return nil
			}
			item := map[string]any{
				"id": m.ID, "turnId": m.TurnID, "role": m.Role, "status": m.Status,
				"createdAt": m.CreatedAt.UTC(), "durationMs": m.DurationMs, "execution": projectDiagnosticExecution(m.Execution),
				"usage": m.Usage, "usageByModel": projectDiagnosticUsage(m.UsageByModel), "eventCount": len(m.Events),
			}
			if a.include && m.Diagnostic != nil && m.Diagnostic.ContentReady {
				item["input"], item["content"] = m.Diagnostic.Input, m.Diagnostic.Reply
			}
			if !addDiagnosticJSON(&buf, item) {
				a.sources["session.messages"].Status, a.sources["session.messages"].Reason = "truncated", "source_limit"
				return diagnostics.ErrArchiveBudget
			}
			if count == 0 {
				from = m.CreatedAt
			}
			count++
			to = m.CreatedAt
			if m.Execution != nil {
				a.lastModel = m.Execution
			}
			a.addTimeline(diagnosticLine{
				At: m.CreatedAt, Source: "session.messages", Kind: "message." + m.Role,
				Seq: uint64(count), TurnID: m.TurnID, Status: m.Status,
			})
			if m.Role != "assistant" {
				return nil
			}
			return a.writeFrames(fmt.Sprintf("%06d-%s", count, diagnostics.ID(m.TurnID)), m.TurnID, 0, m.Events, m.Diagnostic, m.CreatedAt)
		})
	if err != nil && !errors.Is(err, diagnostics.ErrArchiveBudget) {
		return err
	}
	return a.add("session/messages.jsonl", "session.messages", buf.Bytes(), count, from, to)
}

func (a *diagnosticExport) writeFrames(name, turn string, sid uint, raw []json.RawMessage, trace *models.SoloDiagnosticTurn, fallback time.Time) error {
	var buf bytes.Buffer
	var from, to time.Time
	count := 0
	add := func(frame models.DiagnosticFrame) {
		if frame.At.After(a.cutoff) {
			return
		}
		var detail json.RawMessage
		if a.include && trace != nil {
			detail = trace.Details[frame.Index]
		}
		if !addDiagnosticJSON(&buf, struct {
			models.DiagnosticFrame
			Detail json.RawMessage `json:"raw,omitempty"`
		}{frame, detail}) {
			a.sources["agent.acp"].Status, a.sources["agent.acp"].Reason = "truncated", "source_limit"
			return
		}
		if from.IsZero() || frame.At.Before(from) {
			from = frame.At
		}
		if frame.At.After(to) {
			to = frame.At
		}
		count++
		a.addTimeline(diagnosticLine{
			At: frame.At, TimeKind: frame.TimeKind, Source: "agent.acp", Seq: uint64(frame.Index),
			Kind: frame.Kind, SandboxID: sid, TurnID: turn, OpID: frame.OpID, ToolID: frame.ToolID, Status: frame.Status,
		})
	}
	for i, frame := range raw {
		projected := sandbox.DescribeDiagnosticFrame(frame)
		projected.Index = i
		if projected.At.IsZero() {
			projected.At, projected.TimeKind = fallback, "derived"
			if trace != nil && i < len(trace.OffsetsMS) {
				projected.At = trace.StartedAt.Add(time.Duration(trace.OffsetsMS[i]) * time.Millisecond)
				projected.TimeKind = "observed"
			}
		}
		add(projected)
	}
	if trace != nil {
		if missing := trace.Received - len(raw) - len(trace.Tail); missing > 0 {
			a.sources["agent.acp"].Status, a.sources["agent.acp"].Reason = "truncated", "events_capped"
			addDiagnosticJSON(&buf, map[string]int{"dropped": missing})
		}
		for _, item := range trace.Tail {
			add(item)
		}
		if a.include && trace.ContentCapped && a.sources["agent.acp"].Reason == "" {
			a.sources["agent.acp"].Status, a.sources["agent.acp"].Reason = "truncated", "content_limit"
		}
	}
	if a.include && len(raw) > 0 && (trace == nil || !trace.ContentReady) && a.sources["agent.acp"].Reason == "" {
		a.sources["agent.acp"].Status, a.sources["agent.acp"].Reason = "partial", "unverified_historical_content"
	}
	return a.add("agent/acp/"+name+".jsonl", "agent.acp", buf.Bytes(), count, from, to)
}

func (a *diagnosticExport) collectPlatform(tx *gorm.DB) error {
	for _, spec := range []struct{ source, path string }{
		{"platform.trace", "platform/solo-trace.jsonl"},
		{"server.log", "platform/server-log.jsonl"},
		{"gateway.events", "platform/gateway-events.jsonl"},
		{"mcp.activity", "platform/mcp-activity.jsonl"},
	} {
		var buf bytes.Buffer
		var from, to time.Time
		count := 0
		err := pageDiagnosticRows(tx.Where(diagnosticOwnerWhere, models.DiagnosticOwnerSolo, a.session.ID).Where("source = ?", spec.source), "at", a.cutoff, 200,
			func(row models.DiagnosticEvent) (time.Time, any) { return row.At, row.ID },
			func(row models.DiagnosticEvent) error {
				var detail json.RawMessage
				if a.include && json.Valid(row.Detail) {
					detail = row.Detail
				}
				before := buf.Len()
				if !addDiagnosticJSON(&buf, struct {
					models.DiagnosticEvent
					SessionID string          `json:"sessionId"`
					Detail    json.RawMessage `json:"detail,omitempty"`
				}{row, row.OwnerID, detail}) {
					a.sources[spec.source].Status, a.sources[spec.source].Reason = "truncated", "source_limit"
					return diagnostics.ErrArchiveBudget
				}
				if count == 0 {
					from = row.At
				}
				count++
				to = row.At
				if row.Source == "gateway.events" {
					a.observeGateway(row, buf.Len()-before)
				}
				a.addTimeline(diagnosticLine{
					At: row.At, Source: row.Source, Kind: row.Kind, Level: row.Level, Seq: row.ID, SandboxID: row.SandboxID, Tool: row.Tool,
					TurnID: row.TurnID, OpID: row.OpID, Status: row.Status, RequestID: row.RequestID, Instance: row.Instance,
					Previous: row.Previous, PriorInstance: row.PriorInstance, Count: row.Count,
				})
				return nil
			})
		if err != nil && !errors.Is(err, diagnostics.ErrArchiveBudget) {
			return err
		}
		if err := a.add(spec.path, spec.source, buf.Bytes(), count, from, to); err != nil {
			return err
		}
	}
	return nil
}

func (a *diagnosticExport) collectMCP(tx *gorm.DB) error {
	runIDs := slices.Clone(a.legacyRunIDs)
	for _, row := range a.instances {
		if row.RunID != "" && !slices.Contains(runIDs, row.RunID) {
			runIDs = append(runIDs, row.RunID)
		}
	}
	return a.collectMCPAudit(tx, runIDs)
}

func (a *diagnosticExport) finish() error {
	for _, id := range []string{"sandbox.runtime_log", "sandbox.container_log"} {
		source := a.sources[id]
		if len(a.instances) > 0 && source.Status == "empty" {
			source.Status, source.Reason = "missing", "no_archive"
		}
	}
	if a.dropped > 0 && a.sources["platform.trace"].Status == "ok" {
		a.sources["platform.trace"].Status, a.sources["platform.trace"].Reason = "partial", "collector_overflow"
	}
	if err := a.writeTimeline(); err != nil {
		return err
	}
	instances := a.instanceCoverage()
	if err := a.zip.Add(a.prefix+"summary.txt", []byte(a.summary()), 1<<20); err != nil {
		return err
	}
	return a.finishManifest(map[string]any{
		"sessionId": a.session.ID, "status": a.session.Status, "instances": instances, "legacyInstances": a.legacyInstances(),
		"collectorDroppedSinceStart": a.dropped,
	})
}

func (a *diagnosticExport) summary() string {
	var b strings.Builder
	l := a.session.Language()
	b.WriteString(prompts.Text(l, prompts.DiagnosticsHeader, prompts.Args{"ID": a.session.ID, "Status": a.session.Status, "Cutoff": a.cutoff.Format(time.RFC3339Nano)}))
	model := a.lastModel
	if a.live != nil && a.live.Execution != nil {
		model = a.live.Execution
	}
	if model != nil {
		b.WriteString(prompts.Text(l, prompts.DiagnosticsModel, prompts.Args{"Agent": diagnostics.ID(model.AgentName), "Backend": diagnostics.ID(model.Backend), "Model": diagnostics.ID(model.ModelID)}))
	}
	if a.live != nil {
		message := prompts.DiagnosticsUnknown
		switch a.lastTurn.Kind {
		case "turn.sandbox_wait":
			message = prompts.DiagnosticsAwaitSandbox
		case "model.align_started":
			message = prompts.DiagnosticsAlignModel
		case "agent.sandbox_ready":
			message = prompts.DiagnosticsConnect
		case "agent.connected":
			message = prompts.DiagnosticsAwaitAck
		case "agent.prompt_written":
			message = prompts.DiagnosticsAwaitEvent
		case "tool.start", "tool.update":
			message = prompts.DiagnosticsTool
		case "model.output", "model.thinking":
			message = prompts.DiagnosticsOutput
		}
		if a.live.Phase == "settling" {
			message = prompts.DiagnosticsSettling
		}
		for _, pending := range a.pendingMCP {
			if pending.SandboxID == a.live.SandboxID && !pending.At.Before(a.live.Trace.StartedAt) {
				message = prompts.DiagnosticsAwaitMcp
				break
			}
		}
		switch a.lastLifecycle.Status {
		case "exited", "stopped", "not_found":
			message = prompts.DiagnosticsUnavailable
		}
		b.WriteString(prompts.Text(l, prompts.DiagnosticsTurn, prompts.Args{"ID": a.live.TurnID, "State": prompts.Text(l, message, nil)}))
		if !a.lastTurn.At.IsZero() {
			b.WriteString(prompts.Text(l, prompts.DiagnosticsEvidence, prompts.Args{"Kind": a.lastTurn.Kind, "Time": a.lastTurn.At.Format(time.RFC3339Nano)}))
		}
	}
	if a.live == nil && len(a.queue) > 0 {
		b.WriteString(prompts.Text(l, prompts.DiagnosticsQueue, prompts.Args{"Count": len(a.queue)}))
	}
	if !a.lastLifecycle.At.IsZero() {
		b.WriteString(prompts.Text(l, prompts.DiagnosticsSandbox, prompts.Args{"Status": a.lastLifecycle.Status, "Kind": a.lastLifecycle.Kind, "Time": a.lastLifecycle.At.Format(time.RFC3339Nano)}))
	}
	for _, info := range []struct {
		label prompts.Key
		line  diagnosticLine
	}{
		{prompts.DiagnosticsLastProgress, a.latest}, {prompts.DiagnosticsLastError, a.latestError}, {prompts.DiagnosticsLastRetry, a.latestRetry},
	} {
		if !info.line.At.IsZero() {
			fmt.Fprintf(&b, "%s %s · %s · %s\n", prompts.Text(l, info.label, nil), info.line.At.Format(time.RFC3339Nano), info.line.Source, info.line.Kind)
		}
	}
	b.WriteString(prompts.Text(l, prompts.DiagnosticsCoverage, nil))
	for _, source := range a.sourceList() {
		fmt.Fprintf(&b, "%s %s (%d) %s\n", source.ID, source.Status, source.Records, source.Reason)
	}
	return b.String()
}
