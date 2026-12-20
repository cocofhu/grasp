package store

import (
	"context"
	"net/http"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

// sessionVersion matches the binding seen before a lifecycle operation called
// the gateway. Restarts distinguishes successive attempts with no resident.
func sessionVersion(db *gorm.DB, row *models.SoloSession) *gorm.DB {
	return db.Model(&models.SoloSession{}).
		Where("id = ? AND user_id = ? AND status = ? AND sandbox_id = ? AND restarts = ?",
			row.ID, row.UserID, row.Status, row.SandboxID, row.Restarts)
}

func requireSessionMatch(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return apperr.New(http.StatusConflict, apperr.RequestConflict, "session changed during the operation", nil)
	}
	return nil
}

func (s *Records) MarkSoloStopping(id string) (bool, error) {
	result := s.connection().Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusRunning).
		Updates(map[string]any{"status": models.SoloStatusStopping, "error": ""})
	return result.RowsAffected != 0, result.Error
}

func (s *Records) MarkSoloStarting(row *models.SoloSession, now time.Time) (bool, error) {
	stopped := *row
	stopped.Status = models.SoloStatusStopped
	result := sessionVersion(s.connection(), &stopped).
		Updates(map[string]any{"status": models.SoloStatusStarting, "error": "", "last_active_at": &now})
	return result.RowsAffected != 0, result.Error
}

// ClaimStoppedRelease competes with Resume on the same saved generation.
// Once closed, the cleanup sweep can finish a release interrupted at any point.
func (s *Records) ClaimStoppedRelease(ctx context.Context, sandboxID uint) error {
	release, ok := api.StoppedReleaseFromContext(ctx)
	if !ok {
		return nil
	}
	if release.SandboxID != sandboxID {
		return apperr.New(http.StatusConflict, apperr.RequestConflict, "sandbox changed during the operation", nil)
	}
	return s.MarkSoloClosed(ctx, &models.SoloSession{
		ID: release.SessionID, UserID: release.UserID, Status: models.SoloStatusStopped,
		SandboxID: sandboxID, Restarts: release.Restarts,
	}, time.Now())
}

// MarkSoloClosed authorizes cleanup only for the session that was loaded.
func (s *Records) MarkSoloClosed(ctx context.Context, row *models.SoloSession, now time.Time) error {
	return requireSessionMatch(sessionVersion(s.db.For(ctx), row).
		Updates(map[string]any{"status": models.SoloStatusClosed, "closed_at": &now, "error": ""}))
}

// SaveSoloCloseError leaves a replacement session's error state intact.
func (s *Records) SaveSoloCloseError(row *models.SoloSession, message string) {
	closed := *row
	closed.Status = models.SoloStatusClosed
	sessionVersion(s.connection(), &closed).Update("error", message)
}

// SaveSoloRestart claims the next generation before admitting a replacement.
func (s *Records) SaveSoloRestart(ctx context.Context, row *models.SoloSession, needsPreamble bool, now time.Time) error {
	return requireSessionMatch(sessionVersion(s.db.For(ctx), row).Updates(map[string]any{
		"restarts": row.Restarts + 1, "needs_preamble": needsPreamble, "closed_at": nil, "last_active_at": &now,
		"sandbox_id": 0, "status": models.SoloStatusStarting, "error": "",
	}))
}

func (s *Records) SaveSoloRestartError(row *models.SoloSession, message string) {
	sessionVersion(s.connection(), row).
		Updates(map[string]any{"status": models.SoloStatusError, "error": message})
}

func (s *Records) RecordStopFailure(id string, status models.SoloStatus, message string) {
	s.connection().Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusStopping).
		Updates(map[string]any{"status": status, "error": message})
}

func (s *Records) CompleteStop(id string) {
	s.connection().Model(&models.SoloSession{}).Where("id = ? AND status IN ?", id,
		[]models.SoloStatus{models.SoloStatusRunning, models.SoloStatusStopping, models.SoloStatusStopped}).
		Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
}

func (s *Records) CompleteResume(id string, rebuildContext bool) {
	updates := map[string]any{"status": models.SoloStatusRunning, "error": ""}
	if rebuildContext {
		updates["resume_context_pending"] = true
	}
	s.connection().Model(&models.SoloSession{}).Where("id = ? AND status IN ?", id, []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).
		Updates(updates)
}

func (s *Records) RecordResumeFailure(id, message string) {
	s.connection().Model(&models.SoloSession{}).Where("id = ? AND status = ?", id, models.SoloStatusStarting).
		Updates(map[string]any{"status": models.SoloStatusStopped, "error": message})
}
