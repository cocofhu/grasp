package services

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/diagnostics"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/version"
	"gorm.io/gorm"
)

const (
	diagnosticFinalBytes = 12 << 20
	diagnosticEntryBytes = 8 << 20
	diagnosticEntryLimit = 3900
)

const diagnosticZipLimit = 256 << 20

type DiagnosticSource = diagnostics.Source

type DiagnosticPreview struct {
	Mode      string             `json:"mode"`
	Busy      bool               `json:"busy"`
	Instances int                `json:"instances"`
	Sources   []DiagnosticSource `json:"sources"`
	Gaps      bool               `json:"gaps"`
}

type DiagnosticsDownload struct {
	File     *os.File
	Filename string
	Sources  []DiagnosticSource
	release  func()
	close    sync.Once
}

func (d *DiagnosticsDownload) Close() {
	d.close.Do(func() {
		_ = d.File.Close()
		_ = os.Remove(d.File.Name())
		d.release()
	})
}

type diagnosticExportLimiter struct {
	mu     sync.Mutex
	active map[string]bool
}

func (s *diagnosticExportLimiter) begin(id string) (func(), bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active[id] || len(s.active) >= 4 {
		return nil, false
	}
	if s.active == nil {
		s.active = make(map[string]bool)
	}
	s.active[id] = true
	return func() { s.mu.Lock(); delete(s.active, id); s.mu.Unlock() }, true
}

type diagnosticLine = diagnostics.TimelineEntry

type diagnosticArchive struct {
	scopeID      func(string) string
	owner        diagnosticOwner
	sourceIDs    []string
	onLine       func(diagnosticLine)
	zip          *diagnostics.Zip
	prefix       string
	cutoff       time.Time
	include      bool
	instances    []models.DiagnosticSandbox
	sources      map[string]*DiagnosticSource
	timeline     []diagnosticLine
	chunks       []int
	instanceLogs map[uint]map[string]*DiagnosticSource
	files        int
	complete     bool
}

func newDiagnosticArchive(z *diagnostics.Zip, owner diagnosticOwner, cutoff time.Time, include bool, ids []string) *diagnosticArchive {
	a := &diagnosticArchive{scopeID: diagnostics.ID, zip: z, owner: owner, cutoff: cutoff, include: include, sourceIDs: ids, sources: make(map[string]*DiagnosticSource), instanceLogs: make(map[uint]map[string]*DiagnosticSource)}
	for _, id := range ids {
		a.sources[id] = &DiagnosticSource{ID: id, Status: "empty"}
	}
	return a
}
func (a *diagnosticArchive) sourceList() []DiagnosticSource {
	out := make([]DiagnosticSource, 0, len(a.sourceIDs))
	for _, name := range a.sourceIDs {
		out = append(out, *a.sources[name])
	}
	return out
}

func (a *diagnosticArchive) markPending(status, reason string) {
	for _, source := range a.sources {
		if source.Status == "empty" {
			source.Status, source.Reason = status, reason
		}
	}
}

func (a *diagnosticArchive) add(name, source string, data []byte, records int, from, to time.Time) error {
	if len(data) == 0 {
		return nil
	}
	err := diagnostics.ErrArchiveBudget
	if a.files < diagnosticEntryLimit {
		err = a.zip.Add(a.prefix+name, data, diagnosticFinalBytes)
	}
	state := a.sources[source]
	if errors.Is(err, diagnostics.ErrArchiveBudget) {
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
		state.Observe(records, len(data), from, to)
	}
	return nil
}

type diagnosticArchiveError struct{ error }

func (a *diagnosticArchive) addTimeline(line diagnosticLine) {
	if line.At.IsZero() || line.At.After(a.cutoff) {
		return
	}
	if line.TimeKind == "" {
		line.TimeKind = "observed"
	}
	if a.owner.kind == models.DiagnosticOwnerSolo {
		line.SessionID = a.owner.id
	} else {
		line.RunID = a.owner.id
	}
	if a.onLine != nil {
		a.onLine(line)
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

func (a *diagnosticArchive) collectMCPAudit(tx *gorm.DB, runIDs []string) error {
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
			node := a.scopeID(row.NodeID)
			if a.owner.kind == models.DiagnosticOwnerRun {
				row.Outcome = runDiagnosticStatus(row.Outcome)
			}
			item := map[string]any{"occurredAt": row.OccurredAt, "runId": row.RunID, "nodeId": node,
				"tool": mcp.DiagnosticToolName(row.ResourceID), "outcome": row.Outcome}
			if !addDiagnosticJSON(&buf, item) {
				a.sources["mcp.audit"].Status, a.sources["mcp.audit"].Reason = "truncated", "source_limit"
				return diagnostics.ErrArchiveBudget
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
				At: row.OccurredAt, NodeID: node, Tool: mcp.DiagnosticToolName(row.ResourceID), Source: "mcp.audit", Kind: "mcp.completed", Seq: uint64(count), Level: level, Status: row.Outcome,
			})
			return nil
		})
	if err != nil && !errors.Is(err, diagnostics.ErrArchiveBudget) {
		return err
	}
	return a.add("platform/mcp-audit.jsonl", "mcp.audit", buf.Bytes(), count, from, to)
}

func (a *diagnosticArchive) collectSandboxLogs(tx *gorm.DB) error {
	return pageDiagnosticRows(tx.Where(diagnosticOwnerWhere, a.owner.kind, a.owner.id), "at", a.cutoff, 8,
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
			name := fmt.Sprintf("sandbox/%d/runtime/%s-%d-%d.jsonl", row.SandboxID, diagnostics.ID(row.Stream), row.FromOffset, row.ToOffset)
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
				instance.Observe(count, len(data), from, to)
			} else if len(data) != 0 {
				instance.Status, instance.Reason = "truncated", "zip_limit"
			}
			return nil
		})
}

func (a *diagnosticArchive) projectDiagnosticLog(row models.DiagnosticLog) ([]byte, int, time.Time, time.Time) {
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
				line.Kind, line.SID, line.OpID = fields.Event, diagnostics.ID(fields.SID), diagnostics.ID(fields.OID)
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

func (a *diagnosticArchive) writeTimeline() error {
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
		a.sources["timeline"].Observe(count, timeline.Len(), a.timeline[0].At, a.timeline[count-1].At)
	}
	if err := a.zip.Add(a.prefix+"timeline.jsonl", timeline.Bytes(), 4<<20); err != nil {
		return err
	}
	return nil
}
func (a *diagnosticArchive) finishManifest(meta map[string]any) error {
	manifest, err := diagnostics.MarshalManifest(a.cutoff, a.include, a.complete, version.ShortSHA(), a.sourceList(), meta)
	if err != nil {
		return err
	}
	if err := a.zip.Add(a.prefix+"manifest.json", manifest, 0); err != nil {
		return err
	}
	return a.zip.Close()
}
func (a *diagnosticArchive) instanceSource(id uint, source string) *DiagnosticSource {
	if a.instanceLogs[id] == nil {
		a.instanceLogs[id] = make(map[string]*DiagnosticSource)
	}
	if a.instanceLogs[id][source] == nil {
		a.instanceLogs[id][source] = &DiagnosticSource{ID: source, Status: "empty"}
	}
	return a.instanceLogs[id][source]
}
