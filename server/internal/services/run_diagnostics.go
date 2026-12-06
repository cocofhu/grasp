package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/diagnostics"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

var runDiagnosticSources = []string{"run.trace", "run.nodes", "agent.acp", "mcp.activity", "mcp.audit", "server.log", "gateway.events", "sandbox.runtime_log", "sandbox.container_log", "timeline"}

type runDiagnosticExport struct {
	*diagnosticArchive
	scope  RunDiagnosticContent
	status string
	legacy []runDiagnosticLegacy
	visits int
}

type runDiagnosticLegacy struct {
	ArchiveID   uint             `json:"archiveId"`
	NodeID      string           `json:"nodeId,omitempty"`
	Gateway     DiagnosticSource `json:"gateway"`
	RuntimeGap  string           `json:"runtimeGap"`
	gatewayName string
}

func readRunDiagnosticInstances(tx *gorm.DB, id string, cutoff time.Time) ([]models.DiagnosticSandbox, error) {
	var rows []models.DiagnosticSandbox
	err := tx.Where(diagnosticOwnerWhere, models.DiagnosticOwnerRun, id).Where("opened_at <= ?", cutoff).Order("opened_at, sandbox_id").Limit(1001).Find(&rows).Error
	if err != nil || len(rows) >= 1001 {
		return rows, err
	}
	// Older live run sandboxes still carry authenticated run/node attribution.
	// A creating placeholder is not an authoritative gateway handle.
	known := tx.Model(&models.DiagnosticSandbox{}).Select("sandbox_id").Where(diagnosticOwnerWhere, models.DiagnosticOwnerRun, id)
	var live []models.Sandbox
	err = tx.Select("id", "name", "node_id", "created_at", "status").Where("run_id = ? AND purpose = ? AND created_at <= ? AND id NOT IN (?)", id, "run", cutoff, known).
		Order("id").Limit(1001 - len(rows)).Find(&live).Error
	for _, row := range live {
		instance := models.DiagnosticSandbox{OwnerKind: models.DiagnosticOwnerRun, OwnerID: id, SandboxID: row.ID, NodeID: row.NodeID, OpenedAt: row.CreatedAt, Attribution: "current_sandbox"}
		if row.Status != "creating" && row.Status != "pulling" {
			instance.GatewayID = row.Name
		}
		rows = append(rows, instance)
	}
	return rows, err
}

func runDiagnosticMode(status string) string {
	switch status {
	case "queued", "running", "waiting_human":
		return "live"
	}
	return "archived"
}

func (s *SandboxService) PreviewRunDiagnostics(ctx context.Context, id string) (DiagnosticPreview, error) {
	var preview DiagnosticPreview
	err := database.ReadSnapshot(ctx, s.db, func(tx *gorm.DB) error {
		var run models.Run
		if err := tx.Select("id", "status").Take(&run, "id = ?", id).Error; err != nil {
			return err
		}
		instances, err := readRunDiagnosticInstances(tx, id, time.Now().UTC())
		if err != nil {
			return err
		}
		preview.Mode = runDiagnosticMode(run.Status)
		preview.Busy = run.Status == "running"
		preview.Instances = len(instances)
		for _, name := range runDiagnosticSources {
			source := diagnosticCoverage(instances, name)
			if source.Status == "empty" {
				switch name {
				case "gateway.events":
					source.Status = "on_export"
				case "sandbox.runtime_log":
					source.Status = "missing"
					source.Reason = "no_archive"
					for _, i := range instances {
						if i.LastRuntimeAt != nil {
							source.Status = "available"
							source.Reason = ""
							break
						}
					}
				default:
					source.Status = "on_export"
				}
			}
			if source.Reason != "" {
				preview.Gaps = true
			}
			preview.Sources = append(preview.Sources, source)
		}
		return nil
	})
	return preview, err
}

func (s *SandboxService) ExportRunDiagnostics(ctx context.Context, id string, include bool) (*DiagnosticsDownload, error) {
	release, ok := s.diagnostics.exports.begin(id)
	if !ok {
		return nil, soloErr(http.StatusTooManyRequests, apperr.DiagnosticsBusy, "diagnostic export is busy")
	}
	file, err := os.CreateTemp("", "grasp-run-trace-*.zip")
	if err != nil {
		release()
		return nil, err
	}
	download := &DiagnosticsDownload{File: file, release: release}
	defer func() {
		if err != nil {
			download.Close()
		}
	}()
	cutoff := time.Now().UTC()
	stem := fmt.Sprintf("grasp-run-trace-%s-%s", SanitizeDownloadFilename(id[:min(8, len(id))]), cutoff.Format("20060102T150405Z"))
	a := &runDiagnosticExport{diagnosticArchive: newDiagnosticArchive(diagnostics.NewZip(file, diagnosticZipLimit), diagnosticOwner{models.DiagnosticOwnerRun, id}, cutoff, include, runDiagnosticSources)}
	a.prefix = stem + "/"
	work, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	err = database.ReadSnapshot(work, s.db, func(tx *gorm.DB) error {
		var run models.Run
		if e := tx.Select("id", "status", "trace", "started_at").Take(&run, "id = ?", id).Error; e != nil {
			return e
		}
		// This first read establishes the database snapshot. No gateway call
		// or file download is made while a snapshot transaction is open.
		a.cutoff = time.Now().UTC()
		a.status = runDiagnosticStatus(run.Status)
		var e error
		a.instances, e = readRunDiagnosticInstances(tx, id, a.cutoff)
		if e != nil {
			return e
		}
		a.scope, e = s.runContentScope(tx, id, a.instances)
		if e != nil {
			return e
		}
		a.scopeID = a.scope.ID
		if len(a.instances) > 1000 {
			a.instances = a.instances[:1000]
			a.sources["run.nodes"].Status, a.sources["run.nodes"].Reason = "truncated", "instance_limit"
		}
		if e = a.collectRunTrace(run); e != nil {
			return e
		}
		if e = a.collectRunVisits(tx, run.StartedAt); e != nil {
			return e
		}
		if e = a.collectMCPAudit(tx, []string{id}); e != nil {
			return e
		}
		if e = a.collectRunServerLog(tx); e != nil {
			return e
		}
		if e = a.collectSandboxLogs(tx); e != nil {
			return e
		}
		return a.collectArchivedContainers(tx)
	})
	if err != nil {
		if ctx.Err() != nil || !errors.Is(work.Err(), context.DeadlineExceeded) || a.status == "" {
			return nil, err
		}
		for _, source := range a.sources {
			if source.Status == "empty" {
				source.Status, source.Reason = "timeout", "snapshot_deadline"
			} else if source.Status == "ok" {
				source.Status, source.Reason = "partial", "snapshot_deadline"
			}
		}
	}
	if err = a.collectRunGateway(work, s.mgr); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = a.finishRun(); err != nil {
		return nil, err
	}
	if _, err = file.Seek(0, 0); err != nil {
		return nil, err
	}
	download.Filename, download.Sources = stem+".zip", a.sourceList()
	return download, nil
}

func (r RunDiagnosticContent) Text(value string) string {
	if !r.Verified || value == "" {
		return ""
	}
	if value[0] == '{' || value[0] == '[' {
		if clean := r.Mask.JSON([]byte(value)); clean != nil {
			return string(clean)
		}
	}
	return r.Mask.Text(value)
}
func (r RunDiagnosticContent) ID(value string) string {
	if r.Mask.Text(value) != value {
		return ""
	}
	return diagnostics.ID(value)
}
func diagnosticTime(raw string, fallback time.Time) (time.Time, string) {
	if at, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return at.UTC(), "source"
	}
	return fallback.UTC(), "derived"
}
func runEventKind(kind string) string {
	switch kind {
	case "enter", "exit", "pause", "reattach", "resume", "rollback", "transition", "annotation_artifact_write", "artifact_edit",
		"thought", "message", "plan", "tool_call", "commands", "segment", "prompt", "turn_end", "timeline", "liveness":
		return kind
	}
	return "other"
}
func runDiagnosticStatus(status string) string {
	switch status {
	case "queued", "pending", "running", "waiting_human", "completed", "failed", "cancelled", "skipped", "success", "error", "done", "in_progress", "ok", "fail":
		return status
	}
	return ""
}

type runDiagnosticRows struct {
	bytes.Buffer
	count    int
	from, to time.Time
}

func (a *runDiagnosticExport) appendRow(buf *runDiagnosticRows, line diagnosticLine, detail any) bool {
	if line.At.After(a.cutoff) || line.At.IsZero() {
		return true
	}
	line.RunID = a.owner.id
	row := struct {
		diagnosticLine
		Content any `json:"content,omitempty"`
	}{line, detail}
	if !addDiagnosticJSON(&buf.Buffer, row) {
		a.sources[line.Source].Status, a.sources[line.Source].Reason = "truncated", "source_limit"
		return false
	}
	buf.count++
	if buf.from.IsZero() || line.At.Before(buf.from) {
		buf.from = line.At
	}
	if line.At.After(buf.to) {
		buf.to = line.At
	}
	a.addTimeline(line)
	return true
}
func (a *runDiagnosticExport) collectRunTrace(run models.Run) error {
	var buf runDiagnosticRows
	for i, event := range run.Trace {
		at, kind := diagnosticTime(event.At, run.StartedAt)
		line := diagnosticLine{At: at, TimeKind: kind, Seq: uint64(i + 1), Source: "run.trace", Kind: runEventKind(event.Event), NodeID: a.scope.ID(event.NodeID), Iteration: event.Iteration, TargetNodeID: a.scope.ID(event.To)}
		var content any
		if a.include && a.scope.Verified && event.Detail != "" {
			content = a.scope.Text(event.Detail)
		}
		if !a.appendRow(&buf, line, content) {
			break
		}
	}
	return a.add("run/trace.jsonl", "run.trace", buf.Bytes(), buf.count, buf.from, buf.to)
}
func (a *runDiagnosticExport) collectRunVisits(tx *gorm.DB, started time.Time) error {
	var cursor uint
	for {
		var batch []models.StateRun
		err := tx.Where("run_id = ? AND id > ? AND (started_at IS NULL OR started_at <= ?)", a.owner.id, cursor, a.cutoff).
			Select("id", "node_id", "iteration", "status", "started_at", "events", "mcp_calls", "diagnostic_sandbox_id").Order("id").Limit(16).Find(&batch).Error
		if err != nil {
			return err
		}
		for _, v := range batch {
			if a.files >= diagnosticEntryLimit {
				for _, id := range []string{"run.nodes", "agent.acp", "mcp.activity"} {
					a.sources[id].Status, a.sources[id].Reason = "truncated", "zip_limit"
				}
				return nil
			}
			if err := tx.Statement.Context.Err(); err != nil {
				return err
			}
			at := started
			if v.StartedAt != nil {
				at = *v.StartedAt
			}
			if at.IsZero() {
				at = a.cutoff
			}
			if err := a.writeRunVisit(v, at); err != nil {
				return err
			}
			cursor = v.ID
		}
		if len(batch) < 16 {
			return nil
		}
	}
}
func (a *runDiagnosticExport) writeRunVisit(v models.StateRun, at time.Time) error {
	path := fmt.Sprintf("nodes/%d/", v.ID)
	line := diagnosticLine{RunID: a.owner.id, At: at, TimeKind: "derived", Seq: uint64(v.ID), Source: "run.nodes", Kind: "node.visit", Status: runDiagnosticStatus(v.Status), NodeID: a.scope.ID(v.NodeID), Iteration: v.Iteration, SandboxID: v.DiagnosticSandboxID}
	if v.StartedAt != nil {
		line.TimeKind = "source"
	}
	a.addTimeline(line)
	data, err := json.Marshal(line)
	if err != nil {
		return err
	}
	if err = a.add(path+"visit.json", line.Source, data, 1, at, at); err != nil {
		return err
	}
	a.visits++
	var events, calls runDiagnosticRows
	for i, e := range v.Events {
		l := line
		l.At, l.TimeKind = diagnosticTime(e.At, at)
		l.Source, l.Kind, l.Status, l.Seq = "agent.acp", runEventKind(e.Kind), runDiagnosticStatus(e.Status), uint64(i+1)
		var detail any
		if a.include && a.scope.Verified {
			raw, _ := json.Marshal(e)
			detail = a.scope.Mask.JSON(raw)
		}
		if !a.appendRow(&events, l, detail) {
			break
		}
	}
	if err := a.add(path+"events.jsonl", "agent.acp", events.Bytes(), events.count, events.from, events.to); err != nil {
		return err
	}
	for i, m := range v.McpCalls {
		l := line
		l.At, l.TimeKind = diagnosticTime(m.At, at)
		l.Source, l.Kind, l.Seq, l.Tool = "mcp.activity", "mcp.completed", uint64(i+1), mcp.DiagnosticToolName(m.Tool)
		l.Status = "ok"
		if m.IsError {
			l.Status = "fail"
			l.Level = "error"
		}
		var detail any
		if a.include && a.scope.Verified {
			detail = map[string]string{"args": a.scope.Text(m.Args), "result": a.scope.Text(m.Result)}
		}
		if !a.appendRow(&calls, l, detail) {
			break
		}
	}
	return a.add(path+"mcp.jsonl", "mcp.activity", calls.Bytes(), calls.count, calls.from, calls.to)
}
func (a *runDiagnosticExport) collectArchivedContainers(tx *gorm.DB) error {
	byName := make(map[string]models.DiagnosticSandbox, len(a.instances))
	for _, i := range a.instances {
		byName[i.GatewayID] = i
	}
	q := tx.Where("run_id = ?", a.owner.id)
	return pageDiagnosticRows(q, "updated_at", a.cutoff, 8, func(l models.SandboxLog) (time.Time, any) { return l.UpdatedAt, l.ID }, func(l models.SandboxLog) error {
		instance, known := byName[l.Name]
		if known && a.instanceSource(instance.SandboxID, "sandbox.container_log").Records > 0 {
			return nil
		}
		if !known {
			if len(a.legacy) >= 1000 {
				a.sources["sandbox.container_log"].Status, a.sources["sandbox.container_log"].Reason = "truncated", "instance_limit"
				return nil
			}
			a.legacy = append(a.legacy, runDiagnosticLegacy{ArchiveID: l.ID, NodeID: a.scope.ID(l.NodeID), gatewayName: l.Name, Gateway: DiagnosticSource{ID: "gateway.events", Status: "empty"}, RuntimeGap: "no_recorded_binding"})
		}
		line := diagnosticLine{RunID: a.owner.id, NodeID: a.scope.ID(l.NodeID), SandboxID: instance.SandboxID, At: l.UpdatedAt, Source: "sandbox.container_log", Kind: "log.archived", Seq: uint64(l.ID)}
		var body any
		if a.include && known && a.scope.Verified {
			body = a.scope.Text(l.Content)
		} else if a.include {
			a.sources[line.Source].Status, a.sources[line.Source].Reason = "partial", "unverified_content"
		}
		var buf runDiagnosticRows
		a.appendRow(&buf, line, body)
		if known {
			a.instanceSource(instance.SandboxID, line.Source).Observe(buf.count, buf.Len(), buf.from, buf.to)
		}
		return a.add(fmt.Sprintf("sandbox/archive-%d.jsonl", l.ID), line.Source, buf.Bytes(), buf.count, buf.from, buf.to)
	})
}

func (a *runDiagnosticExport) collectRunServerLog(tx *gorm.DB) error {
	var buf runDiagnosticRows
	query := tx.Where(diagnosticOwnerWhere, models.DiagnosticOwnerRun, a.owner.id).Where("source = ?", "server.log")
	err := pageDiagnosticRows(query, "at", a.cutoff, 100,
		func(e models.DiagnosticEvent) (time.Time, any) { return e.At, e.ID },
		func(e models.DiagnosticEvent) error {
			line := diagnosticLine{At: e.At, Source: "server.log", Kind: "server.log", Level: a.scope.ID(e.Level), SandboxID: e.SandboxID, Seq: e.ID, RequestID: a.scope.ID(e.RequestID)}
			var content any
			if a.include && len(e.Detail) > 0 {
				content = a.scope.Mask.JSON(e.Detail)
			}
			if !a.appendRow(&buf, line, content) {
				return diagnostics.ErrArchiveBudget
			}
			return nil
		})
	if err != nil && !errors.Is(err, diagnostics.ErrArchiveBudget) {
		return err
	}
	return a.add("platform/server.jsonl", "server.log", buf.Bytes(), buf.count, buf.from, buf.to)
}
