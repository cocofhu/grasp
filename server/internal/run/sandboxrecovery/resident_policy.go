package sandboxrecovery

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/rs/zerolog/log"
)

// MarkVisitReady records the first time the node's active visit had a sandbox.
func (r *Reader) MarkVisitReady(runID, nodeID string, at time.Time) {
	if runID == "" || nodeID == "" {
		return
	}
	var sr models.StateRun
	if err := r.db.Select("id").Where("run_id = ? AND node_id = ? AND status IN ?", runID, nodeID,
		[]models.NodeRunStatus{models.NodeRunStatusRunning, models.NodeRunStatusWaitingHuman}).Order("id desc").First(&sr).Error; err != nil {
		return
	}
	if err := r.db.Model(&models.StateRun{}).Where("id = ? AND sandbox_ready_at IS NULL", sr.ID).
		Update("sandbox_ready_at", at).Error; err != nil {
		log.Warn().Err(err).Str("run", runID).Str("node", nodeID).Msg("stamp sandbox ready failed")
	}
}

func (r *Reader) SetKeepAlive(id string, on bool) error {
	return r.db.Model(&models.Run{}).Where("id = ?", id).Update("keep_alive", on).Error
}

func (r *Reader) KeepAlive(id string) (int64, error) {
	var count int64
	err := r.db.Model(&models.Run{}).Where("id = ? AND keep_alive = ?", id, true).Count(&count).Error
	return count, err
}

// CaptureRepos reads the repositories frozen on a Run for the capture scope.
func (r *Reader) CaptureRepos(ctx context.Context, id string) ([]models.SessionRepo, error) {
	var row models.Run
	err := r.db.WithContext(ctx).Select("id", "repos").Where("id = ?", id).Take(&row).Error
	return row.Repos, err
}
