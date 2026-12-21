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

// sessionBinding also identifies a restart that has not yet acquired a resident.
func sessionBinding(db *gorm.DB, row *models.SoloSession) *gorm.DB {
	return db.Model(&models.SoloSession{}).
		Where("id = ? AND user_id = ? AND sandbox_id = ? AND restarts = ?",
			row.ID, row.UserID, row.SandboxID, row.Restarts)
}

func sessionVersion(db *gorm.DB, row *models.SoloSession) *gorm.DB {
	q := sessionBinding(db, row).Where("status = ?", row.Status)
	if row.SandboxID != 0 || row.Status == models.SoloStatusStopped {
		// A stop and resume can restore the same status, sandbox and
		// restart count. Resume always advances last_active_at.
		q = q.Where(map[string]any{"last_active_at": row.LastActiveAt})
	}
	return q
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

func (s *Records) MarkSoloStopping(row *models.SoloSession) (bool, error) {
	result := s.lifecycleAttempt(row).Where("status = ?", models.SoloStatusRunning).
		Updates(map[string]any{"status": models.SoloStatusStopping, "error": ""})
	return result.RowsAffected != 0, result.Error
}

func (s *Records) MarkSoloStarting(row *models.SoloSession, now time.Time) (bool, error) {
	stopped := *row
	stopped.Status = models.SoloStatusStopped
	// MySQL persists milliseconds. Two resumes in one tick must still
	// invalidate requests holding the previous stop's timestamp.
	now = now.Truncate(time.Millisecond)
	if prev := row.LastActiveAt; prev != nil && !now.After(*prev) {
		now = prev.Truncate(time.Millisecond).Add(time.Millisecond)
	}
	result := sessionVersion(s.connection(), &stopped).
		Updates(map[string]any{"status": models.SoloStatusStarting, "error": "", "last_active_at": &now})
	if result.Error == nil && result.RowsAffected != 0 {
		row.LastActiveAt = &now
	}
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
		SandboxID: sandboxID, Restarts: release.Restarts, LastActiveAt: release.LastActiveAt,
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
	now = now.Truncate(time.Millisecond)
	err := requireSessionMatch(sessionVersion(s.db.For(ctx), row).Updates(map[string]any{
		"restarts": row.Restarts + 1, "needs_preamble": needsPreamble, "closed_at": nil, "last_active_at": &now,
		"sandbox_id": 0, "status": models.SoloStatusStarting, "error": "",
	}))
	if err == nil {
		row.LastActiveAt = &now
	}
	return err
}

// SaveSoloRestartError settles only an unbound attempt. A later admission,
// close or restart makes the failure obsolete, including on a delayed retry.
func (s *Records) SaveSoloRestartError(row *models.SoloSession, message string) (bool, error) {
	result := sessionVersion(s.connection(), row).
		Updates(map[string]any{"status": models.SoloStatusError, "error": message})
	return result.RowsAffected != 0, result.Error
}

// A stop or resume can publish its result before the worker returns. The
// next resume advances last_active_at even if it reuses the same resident.
func (s *Records) lifecycleAttempt(row *models.SoloSession) *gorm.DB {
	return sessionBinding(s.connection(), row).Where(map[string]any{"last_active_at": row.LastActiveAt})
}

func (s *Records) RecordStopFailure(row *models.SoloSession, status models.SoloStatus, message string) {
	s.lifecycleAttempt(row).Where("status = ?", models.SoloStatusStopping).
		Updates(map[string]any{"status": status, "error": message})
}

func (s *Records) CompleteStop(row *models.SoloSession) bool {
	result := s.lifecycleAttempt(row).Where("status = ?", models.SoloStatusStopping).
		Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
	return result.Error == nil && result.RowsAffected != 0
}

// CompleteResume publishes readiness and the first turn's history requirement
// together. A late callback must not re-arm history after the turn consumed it.
func (s *Records) CompleteResume(row *models.SoloSession, rebuildContext bool) bool {
	updates := map[string]any{"status": models.SoloStatusRunning, "error": ""}
	if rebuildContext {
		updates["resume_context_pending"] = true
	}
	result := s.lifecycleAttempt(row).Where("status = ?", models.SoloStatusStarting).Updates(updates)
	return result.Error == nil && result.RowsAffected > 0
}

func (s *Records) RecordResumeFailure(row *models.SoloSession, message string) bool {
	result := s.lifecycleAttempt(row).Where("status = ?", models.SoloStatusStarting).
		Updates(map[string]any{"status": models.SoloStatusStopped, "error": message})
	return result.Error == nil && result.RowsAffected == 1
}
