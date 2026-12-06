package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"

	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/diagnostics"
	"github.com/cocofhu/grasp/internal/models"

	"gorm.io/gorm"
)

func (s *SoloService) PreviewDiagnostics(ctx context.Context, id, user string) (DiagnosticPreview, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return DiagnosticPreview{}, err
	}
	db := s.db.WithContext(ctx)
	instances, err := readDiagnosticInstances(db, *row)
	if err != nil {
		return DiagnosticPreview{}, err
	}
	out := DiagnosticPreview{Mode: "archived", Instances: len(instances)}
	if c := s.lookup(id); c != nil {
		out.Busy = !c.sess.Ready()
	}
	s.mu.Lock()
	paused := s.pausedSandboxes[row.SandboxID]
	s.mu.Unlock()
	for _, instance := range instances {
		if instance.SandboxID == row.SandboxID && instance.UnavailableAt != nil {
			paused = true
		}
	}
	if !paused && (out.Busy || row.Status == models.SoloStatusRunning || row.Status == models.SoloStatusStarting) {
		out.Mode = "live"
	}
	for _, source := range diagnosticSources {
		state := diagnosticCoverage(instances, source)
		out.Sources = append(out.Sources, state)
		switch state.Status {
		case "expired", "partial", "not_supported", "failed", "timeout", "missing":
			out.Gaps = true
		}
	}
	return out, nil
}

// ExportDiagnostics packages one read-only view of persisted diagnostics and
// a single in-memory turn snapshot. It does not consult a live sandbox.
func (s *SoloService) ExportDiagnostics(ctx context.Context, id, user string, content bool) (*DiagnosticsDownload, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	release, ok := s.exports.begin(id)
	if !ok {
		return nil, soloErr(http.StatusTooManyRequests, apperr.DiagnosticsBusy, "diagnostic export is busy")
	}
	file, err := os.CreateTemp("", "grasp-solo-trace-*.zip")
	if err != nil {
		release()
		return nil, soloErr(http.StatusServiceUnavailable, apperr.DiagnosticsUnavailable, "cannot create diagnostic archive")
	}
	cutoff, live, queue := s.diagnosticCutoff(id, content)
	if live != nil && content && !live.Trace.ContentReady {
		s.diagnosticTurnContent(&live.Trace, live.SandboxID, live.Trace.Input, live.Trace.Reply, live.Events)
	}
	stem := fmt.Sprintf("grasp-solo-trace-%s-%s", SanitizeDownloadFilename(row.ID[:min(8, len(row.ID))]), cutoff.Format("20060102T150405Z"))
	d := &DiagnosticsDownload{
		File: file, release: release,
		Filename: stem + ".zip",
	}
	bodyCtx, cancel := context.WithTimeout(ctx, 75*time.Second)
	col := newDiagnosticExport(diagnostics.NewZip(file, diagnosticZipLimit), *row, cutoff, content, live)
	col.prefix, col.queue = stem+"/", queue
	err = database.ReadSnapshot(bodyCtx, s.db, col.collect)
	packTimedOut := errors.Is(bodyCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded)
	cancel()
	if ctx.Err() != nil {
		d.Close()
		return nil, ctx.Err()
	}
	if err != nil && !packTimedOut {
		d.Close()
		return nil, soloErr(http.StatusServiceUnavailable, apperr.DiagnosticsUnavailable, "cannot read diagnostic records")
	}
	if packTimedOut {
		col.markPending("timeout", "deadline")
	}
	if s.sbx != nil && s.sbx.diagnostics != nil {
		col.dropped = s.sbx.diagnostics.ownerDrops(diagnosticOwner{models.DiagnosticOwnerSolo, id})
	}
	if err := col.finish(); err != nil {
		d.Close()
		return nil, soloErr(http.StatusServiceUnavailable, apperr.DiagnosticsUnavailable, "cannot write diagnostic archive")
	}
	if _, err := file.Seek(0, 0); err != nil {
		d.Close()
		return nil, soloErr(http.StatusServiceUnavailable, apperr.DiagnosticsUnavailable, "cannot open diagnostic archive")
	}
	d.Sources = col.sourceList()
	return d, nil
}

func readDiagnosticInstances(db *gorm.DB, session models.SoloSession) ([]models.DiagnosticSandbox, error) {
	var rows []models.DiagnosticSandbox
	err := db.Where(diagnosticOwnerWhere, models.DiagnosticOwnerSolo, session.ID).Order("opened_at, sandbox_id").Limit(1000).Find(&rows).Error
	for i := range rows {
		rows[i].Attribution = "recorded"
	}
	if err != nil || session.SandboxID == 0 {
		return rows, err
	}
	for _, row := range rows {
		if row.SandboxID == session.SandboxID {
			return rows, nil
		}
	}
	// Older sessions retain a provable link to their current sandbox only.
	var current models.Sandbox
	err = db.Select("id", "thread_id", "name", "run_id", "created_at").
		Take(&current, "id = ? AND thread_id = ? AND purpose = ?", session.SandboxID, session.ID, SandboxPurposeSolo).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return rows, nil
	}
	if err != nil {
		return nil, err
	}
	rows = append(rows, models.DiagnosticSandbox{
		SandboxID: current.ID, OwnerKind: models.DiagnosticOwnerSolo, OwnerID: session.ID, GatewayID: current.Name, RunID: current.RunID, OpenedAt: current.CreatedAt, Attribution: "current_sandbox",
	})
	return rows, nil
}

var diagnosticSources = []string{"session.messages", "agent.acp", "platform.trace", "server.log", "gateway.events", "mcp.activity", "mcp.audit", "sandbox.runtime_log", "sandbox.container_log", "timeline"}

func diagnosticCoverage(instances []models.DiagnosticSandbox, source string) DiagnosticSource {
	out := DiagnosticSource{ID: source, Status: "empty"}
	for _, instance := range instances {
		switch source {
		case "gateway.events":
			observeDiagnosticCoverage(&out, instance.GatewayState, instance.GatewayPruned > 0)
		case "sandbox.runtime_log":
			observeDiagnosticCoverage(&out, instance.RuntimeState, instance.RuntimePruned > 0)
		case "sandbox.container_log":
			observeDiagnosticCoverage(&out, "", instance.ContainerPruned > 0)
		}
	}
	return out
}

func observeDiagnosticCoverage(source *DiagnosticSource, state string, expired bool) {
	switch {
	case expired:
		source.Status, source.Reason = "expired", "retention"
	case source.Status == "expired" || state == "":
	case state == "not_supported" || state == "failed" || state == "timeout":
		source.Status, source.Reason = state, "collector_status"
	}
}
