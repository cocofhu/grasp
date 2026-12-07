package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// SandboxViewForRunNode returns the sandbox view for a workflow run's node,
// using the same DB lookup as PreviewService.SandboxForRunNode (latest by
// updated_at). ErrSandboxAbsent means there is no record, or the container is
// not running and the row is not creating or pulling. creating and pulling
// are returned as views so the UI can keep waiting.
func (s *SandboxService) SandboxViewForRunNode(ctx context.Context, runID, nodeID string) (*SandboxView, error) {
	row, err := runNodeSandboxRow(s.db, runID, nodeID)
	if err != nil {
		return nil, ErrSandboxAbsent
	}
	// A sandbox still provisioning (pulling image / creating container) is
	// surfaced as-is so the UI can render pull/create loading instead of absence.
	// Running rows require a live container.
	if row.Status != models.SandboxStatusCreating && row.Status != models.SandboxStatusPulling && s.mgr.Status(ctx, row.Name) != string(models.SandboxObservationRunning) {
		return nil, ErrSandboxAbsent
	}
	v := s.view(ctx, &row)
	return &v, nil
}

// NodeSandboxLog returns the container logs for a workflow run's node sandbox.
// If the sandbox is still live, it fetches fresh logs from the container
// (including a successful empty read → live=true); otherwise it falls back to
// the archived snapshot captured at teardown. Live read failures are returned
// to the caller and must not be disguised as "no log source".
func (s *SandboxService) NodeSandboxLog(ctx context.Context, runID, nodeID string) (content string, live bool, err error) {
	var row models.Sandbox
	var e error
	if nodeID != "" {
		row, e = runNodeSandboxRow(s.db, runID, nodeID)
	} else {
		e = s.db.Where("run_id = ? AND purpose = ?", runID, "run").Order("updated_at desc").First(&row).Error
	}
	if e == nil {
		if s.mgr.Status(ctx, row.Name) == string(models.SandboxObservationRunning) {
			out, lerr := s.mgr.Logs(ctx, row.Name, 5000)
			if lerr != nil {
				return "", false, lerr
			}
			return out, true, nil
		}
	}
	var rec models.SandboxLog
	rq := s.db.Where("run_id = ?", runID)
	if nodeID != "" {
		rq = rq.Where("node_id = ?", nodeID)
	}
	if e := rq.Order("updated_at desc").First(&rec).Error; e != nil {
		if row.Shared && row.Name != "" && s.db.Where("name = ?", row.Name).First(&rec).Error == nil {
			return rec.Content, false, nil
		}
		return "", false, gorm.ErrRecordNotFound
	}
	return rec.Content, false, nil
}
