package services

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/solodiag"
	"gorm.io/gorm"
)

const (
	diagnosticFinalBytes = 12 << 20
	diagnosticEntryBytes = 8 << 20
	diagnosticEntryLimit = 3900
)

type diagnosticLine struct {
	SessionID     string    `json:"sessionId,omitempty"`
	At            time.Time `json:"ts"`
	TimeKind      string    `json:"tsKind,omitempty"`
	Source        string    `json:"source"`
	Seq           uint64    `json:"seq"`
	Kind          string    `json:"kind"`
	Level         string    `json:"level,omitempty"`
	SandboxID     uint      `json:"sandboxId,omitempty"`
	TurnID        string    `json:"turnId,omitempty"`
	OpID          string    `json:"opId,omitempty"`
	SID           string    `json:"sid,omitempty"`
	ToolID        string    `json:"toolCallId,omitempty"`
	Tool          string    `json:"tool,omitempty"`
	RequestID     string    `json:"requestId,omitempty"`
	Instance      string    `json:"providerInstance,omitempty"`
	PriorInstance string    `json:"previousProviderInstance,omitempty"`
	Status        string    `json:"status,omitempty"`
	Previous      string    `json:"previous,omitempty"`
	Count         int64     `json:"count,omitempty"`
}

type diagnosticExport struct {
	zip           *solodiag.Zip
	prefix        string
	session       models.SoloSession
	cutoff        time.Time
	include       bool
	live          *soloDiagnosticLive
	queue         []diagnosticQueueEntry
	instances     []models.DiagnosticSandbox
	legacyRunIDs  []string
	sources       map[string]*DiagnosticSource
	timeline      []diagnosticLine
	chunks        []int
	instanceLogs  map[uint]map[string]*DiagnosticSource
	providers     map[uint][]diagnosticProvider
	pendingMCP    map[string]diagnosticLine
	lastLifecycle diagnosticLine
	lastModel     *models.ChatExecution
	latest        diagnosticLine
	latestError   diagnosticLine
	latestRetry   diagnosticLine
	lastTurn      diagnosticLine
	serverVersion string
	dropped       uint64
	files         int
	complete      bool
}

func newDiagnosticExport(z *solodiag.Zip, session models.SoloSession, cutoff time.Time, include bool, live *soloDiagnosticLive) *diagnosticExport {
	a := &diagnosticExport{
		zip: z, session: session, cutoff: cutoff, include: include, live: live,
		sources: make(map[string]*DiagnosticSource), instanceLogs: make(map[uint]map[string]*DiagnosticSource),
		providers: make(map[uint][]diagnosticProvider), pendingMCP: make(map[string]diagnosticLine),
	}
	for _, name := range diagnosticSources {
		a.sources[name] = &DiagnosticSource{ID: name, Status: "empty"}
	}
	return a
}

func (a *diagnosticExport) sourceList() []DiagnosticSource {
	out := make([]DiagnosticSource, 0, len(diagnosticSources))
	for _, name := range diagnosticSources {
		out = append(out, *a.sources[name])
	}
	return out
}

func (a *diagnosticExport) markPending(status, reason string) {
	for _, source := range a.sources {
		if source.Status == "empty" {
			source.Status, source.Reason = status, reason
		}
	}
}

func (a *diagnosticExport) add(name, source string, data []byte, records int, from, to time.Time) error {
	if len(data) == 0 {
		return nil
	}
	err := solodiag.ErrArchiveBudget
	if a.files < diagnosticEntryLimit {
		err = a.zip.Add(a.prefix+name, data, diagnosticFinalBytes)
	}
	state := a.sources[source]
	if errors.Is(err, solodiag.ErrArchiveBudget) {
		if state != nil {
			state.Status, state.Reason = "truncated", "zip_limit"
		}
		return nil
	}
	if err != nil {
		return diagnosticArchiveError{err}
	}
	a.files++
	if state != nil {
		state.observe(records, len(data), from, to)
	}
	return nil
}

type diagnosticArchiveError struct{ error }

func (a *diagnosticExport) addTimeline(line diagnosticLine) {
	if line.At.IsZero() || line.At.After(a.cutoff) {
		return
	}
	if line.TimeKind == "" {
		line.TimeKind = "observed"
	}
	line.SessionID = a.session.ID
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
	chunk := line.Kind == "model.output" || line.Kind == "model.thinking" || line.Kind == "other"
	if len(a.timeline) >= 18000 {
		a.sources["timeline"].Status, a.sources["timeline"].Reason = "truncated", "record_limit"
		if !chunk && len(a.chunks) > 0 {
			i := a.chunks[len(a.chunks)-1]
			a.chunks = a.chunks[:len(a.chunks)-1]
			a.timeline[i] = line
		}
		return
	}
	if chunk {
		a.chunks = append(a.chunks, len(a.timeline))
	}
	a.timeline = append(a.timeline, line)
}

func addDiagnosticJSON(buf *bytes.Buffer, item any) bool {
	body, err := json.Marshal(item)
	if err != nil || buf.Len()+len(body)+1 > diagnosticEntryBytes {
		return false
	}
	buf.Write(body)
	buf.WriteByte('\n')
	return true
}

// pageDiagnosticRows uses the same composite key for the order and the
// bookmark. It works with both UUID and integer primary keys.
func pageDiagnosticRows[T any](db *gorm.DB, column string, cutoff time.Time, limit int,
	key func(T) (time.Time, any), consume func(T) error) error {
	var at time.Time
	var last any
	for {
		if err := db.Statement.Context.Err(); err != nil {
			return err
		}
		page := db.Session(&gorm.Session{}).Where(column+" <= ?", cutoff)
		if last != nil {
			page = page.Where("("+column+" > ? OR ("+column+" = ? AND id > ?))", at, at, last)
		}
		var batch []T
		if err := page.Order(column + ", id").Limit(limit).Find(&batch).Error; err != nil {
			return err
		}
		for _, row := range batch {
			if err := db.Statement.Context.Err(); err != nil {
				return err
			}
			if err := consume(row); err != nil {
				return err
			}
		}
		if len(batch) < limit {
			return nil
		}
		at, last = key(batch[len(batch)-1])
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
		if err := a.writeFrames("live-"+solodiag.ID(a.live.TurnID), a.live.TurnID, a.live.SandboxID, a.live.Events, &a.live.Trace, a.cutoff); err != nil {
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
			"restarts": a.session.Restarts, "sandboxId": a.session.SandboxID, "agent": solodiag.ID(a.session.AgentName),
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
	out.AgentName, out.Backend = solodiag.ID(out.AgentName), solodiag.ID(out.Backend)
	out.ConfigurationID, out.ModelID = solodiag.ID(out.ConfigurationID), solodiag.ID(out.ModelID)
	out.ReasoningEffort, out.ServiceTier = solodiag.ID(out.ReasoningEffort), solodiag.ID(out.ServiceTier)
	return &out
}

func projectDiagnosticUsage(value models.TokenUsageByModel) models.TokenUsageByModel {
	result := make(models.TokenUsageByModel)
	for id, usage := range value {
		key := solodiag.ID(id)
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
				return solodiag.ErrArchiveBudget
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
			return a.writeFrames(fmt.Sprintf("%06d-%s", count, solodiag.ID(m.TurnID)), m.TurnID, 0, m.Events, m.Diagnostic, m.CreatedAt)
		})
	if err != nil && !errors.Is(err, solodiag.ErrArchiveBudget) {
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
					return solodiag.ErrArchiveBudget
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
		if err != nil && !errors.Is(err, solodiag.ErrArchiveBudget) {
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
	if len(runIDs) == 0 {
		return nil
	}
	var buf bytes.Buffer
	var from, to time.Time
	count := 0
	query := tx.Where("action = ? AND run_id IN ?", models.AuditActionMCPCall, runIDs).
		Select("id", "occurred_at", "run_id", "node_id", "resource_id", "outcome")
	err := pageDiagnosticRows(query, "occurred_at", a.cutoff, 200,
		func(row models.AuditEvent) (time.Time, any) { return row.OccurredAt, row.ID },
		func(row models.AuditEvent) error {
			item := map[string]any{"occurredAt": row.OccurredAt, "runId": row.RunID, "nodeId": row.NodeID,
				"tool": mcp.DiagnosticToolName(row.ResourceID), "outcome": row.Outcome}
			if !addDiagnosticJSON(&buf, item) {
				a.sources["mcp.audit"].Status, a.sources["mcp.audit"].Reason = "truncated", "source_limit"
				return solodiag.ErrArchiveBudget
			}
			if count == 0 {
				from = row.OccurredAt
			}
			count++
			to = row.OccurredAt
			level := "info"
			if row.Outcome == models.AuditOutcomeFail {
				level = "error"
			}
			a.addTimeline(diagnosticLine{
				At: row.OccurredAt, Source: "mcp.audit", Kind: "mcp.completed", Seq: uint64(count), Level: level, Status: row.Outcome,
			})
			return nil
		})
	if err != nil && !errors.Is(err, solodiag.ErrArchiveBudget) {
		return err
	}
	return a.add("platform/mcp-audit.jsonl", "mcp.audit", buf.Bytes(), count, from, to)
}

func (a *diagnosticExport) collectSandboxLogs(tx *gorm.DB) error {
	return pageDiagnosticRows(tx.Where(diagnosticOwnerWhere, models.DiagnosticOwnerSolo, a.session.ID), "at", a.cutoff, 8,
		func(row models.DiagnosticLog) (time.Time, any) { return row.At, row.ID },
		func(row models.DiagnosticLog) error {
			source := a.sources[row.Source]
			if source == nil {
				return nil
			}
			if row.Gap || row.Truncated {
				source.Status, source.Reason = "partial", "log_gap"
			}
			instance := a.instanceSource(row.SandboxID, row.Source)
			if row.Gap || row.Truncated {
				instance.Status, instance.Reason = "partial", "log_gap"
			} else if a.include && row.Restricted {
				instance.Status, instance.Reason = "partial", "unverified_historical_content"
				if source.Reason == "" {
					source.Status, source.Reason = instance.Status, instance.Reason
				}
			}
			data, count, from, to := a.projectDiagnosticLog(row)
			name := fmt.Sprintf("sandbox/%d/runtime/%s-%d-%d.jsonl", row.SandboxID, solodiag.ID(row.Stream), row.FromOffset, row.ToOffset)
			if row.Source == "sandbox.container_log" {
				name = fmt.Sprintf("sandbox/%d/container-%d.jsonl", row.SandboxID, row.ID)
			}
			if row.Source == "sandbox.container_log" && a.include {
				name = fmt.Sprintf("sandbox/%d/container-%d.log", row.SandboxID, row.ID)
			}
			files := a.files
			if err := a.add(name, row.Source, data, count, from, to); err != nil {
				return err
			}
			if a.files > files {
				instance.observe(count, len(data), from, to)
			} else if len(data) != 0 {
				instance.Status, instance.Reason = "truncated", "zip_limit"
			}
			return nil
		})
}

func (a *diagnosticExport) projectDiagnosticLog(row models.DiagnosticLog) ([]byte, int, time.Time, time.Time) {
	var buf bytes.Buffer
	count := 0
	var first, last time.Time
	for _, raw := range bytes.Split(row.Data, []byte{'\n'}) {
		if len(raw) == 0 {
			continue
		}
		var fields struct {
			At      time.Time `json:"ts"`
			Level   string    `json:"level"`
			Event   string    `json:"event"`
			SID     string    `json:"sid"`
			OID     string    `json:"oid"`
			Dropped int64     `json:"dropped"`
		}
		line := diagnosticLine{At: row.At, Source: row.Source, SandboxID: row.SandboxID, Kind: "log.observed", Seq: uint64(count + 1)}
		if json.Unmarshal(raw, &fields) == nil {
			if !fields.At.IsZero() {
				line.At, line.TimeKind = fields.At.UTC(), "source"
			}
			if line.At.After(a.cutoff) {
				continue
			}
			switch fields.Level {
			case "debug", "info", "warn", "error":
				line.Level = fields.Level
			}
			switch fields.Event {
			case "agent.prompt_begin", "diagnostic.rows_dropped":
				line.Kind, line.SID, line.OpID = fields.Event, solodiag.ID(fields.SID), solodiag.ID(fields.OID)
				line.Count = fields.Dropped
				a.addTimeline(line)
			}
		}
		count++
		if first.IsZero() || line.At.Before(first) {
			first = line.At
		}
		if line.At.After(last) {
			last = line.At
		}
		if a.include && !row.Restricted {
			buf.Write(raw)
			buf.WriteByte('\n')
		} else {
			addDiagnosticJSON(&buf, line)
		}
	}
	return buf.Bytes(), count, first, last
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
	slices.SortStableFunc(a.timeline, func(x, y diagnosticLine) int {
		if x.At.Equal(y.At) {
			if bySource := strings.Compare(x.Source, y.Source); bySource != 0 {
				return bySource
			}
			if x.Seq < y.Seq {
				return -1
			}
			if x.Seq > y.Seq {
				return 1
			}
			return strings.Compare(x.TurnID, y.TurnID)
		}
		return x.At.Compare(y.At)
	})
	var timeline bytes.Buffer
	count := 0
	for _, line := range a.timeline {
		if timeline.Len() >= 5<<20 || !addDiagnosticJSON(&timeline, line) {
			a.sources["timeline"].Status, a.sources["timeline"].Reason = "truncated", "timeline_budget"
			break
		}
		count++
	}
	if count > 0 {
		a.sources["timeline"].observe(count, timeline.Len(), a.timeline[0].At, a.timeline[count-1].At)
	}
	if err := a.zip.Add(a.prefix+"timeline.jsonl", timeline.Bytes(), 4<<20); err != nil {
		return err
	}
	instances := a.instanceCoverage()
	if err := a.zip.Add(a.prefix+"summary.txt", []byte(a.summary()), 1<<20); err != nil {
		return err
	}
	manifest, err := json.MarshalIndent(map[string]any{
		"format": "grasp.solo-trace/1", "sessionId": a.session.ID, "status": a.session.Status,
		"cutoff": a.cutoff, "exportedAt": time.Now().UTC(), "includeContent": a.include,
		"serverCommit": a.serverVersion, "sources": a.sourceList(), "instances": instances, "legacyInstances": a.legacyInstances(),
		"redaction":                  map[string]string{"rules": "grasp.solo-trace/1", "knownValues": "scoped_at_capture"},
		"collectorDroppedSinceStart": a.dropped, "complete": a.complete,
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := a.zip.Add(a.prefix+"manifest.json", manifest, 0); err != nil {
		return err
	}
	return a.zip.Close()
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
		b.WriteString(prompts.Text(l, prompts.DiagnosticsModel, prompts.Args{"Agent": solodiag.ID(model.AgentName), "Backend": solodiag.ID(model.Backend), "Model": solodiag.ID(model.ModelID)}))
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
