package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
)

// ClosedSandboxBindings returns only explicit close decisions for the given
// residents. The caller must also match the resident's thread ID.
func (s *Records) ClosedSandboxBindings(ctx context.Context, ids []uint) (map[string]uint, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []models.SoloSession
	if err := s.db.For(ctx).Select("id", "sandbox_id").
		Where("sandbox_id IN ? AND status = ?", ids, models.SoloStatusClosed).Find(&rows).Error; err != nil {
		return nil, err
	}
	bindings := make(map[string]uint, len(rows))
	for _, row := range rows {
		bindings[row.ID] = row.SandboxID
	}
	return bindings, nil
}

// PendingSandboxStop captures the attempt before a sweep waits for the guest.
func (s *Records) PendingSandboxStop(ctx context.Context, id uint) (*models.SoloSession, bool) {
	var row models.SoloSession
	result := s.db.For(ctx).Select("id", "user_id", "sandbox_id", "restarts", "status", "last_active_at").
		Where("sandbox_id = ? AND status = ?", id, models.SoloStatusStopping).Find(&row)
	return &row, result.Error == nil && result.RowsAffected != 0
}

// ReconcileSandboxStop repairs only the pending stop. A session waiting
// for an explicit resume still needs the resident's reconnect acknowledgement.
func (s *Records) ReconcileSandboxStop(id uint, status models.SoloStatus) {
	s.connection().Model(&models.SoloSession{}).
		Where("sandbox_id = ? AND status = ?", id, models.SoloStatusStopping).Update("status", status)
}

// ResumePending revalidates the session attempt after acquiring the worker claim.
func (s *Records) ResumePending(row *models.SoloSession) bool {
	var n int64
	return row.Status == models.SoloStatusStarting && sessionVersion(s.connection(), row).Count(&n).Error == nil && n != 0
}

// SandboxKeepAlive counts the sessions keeping this resident alive.
func (s *Records) SandboxKeepAlive(id uint) (int64, error) {
	var count int64
	err := s.connection().Model(&models.SoloSession{}).Where("sandbox_id = ? AND keep_alive = ?", id, true).Count(&count).Error
	return count, err
}

func (s *Records) SandboxSessionStatus(id uint) (models.SoloStatus, error) {
	row, err := s.SessionForResident(id)
	return row.Status, err
}

func (s *Records) OwnsSandbox(id uint, username string) bool {
	var count int64
	err := s.connection().Model(&models.SoloSession{}).Where("sandbox_id = ? AND user_id = ?", id, username).Count(&count).Error
	return err == nil && count > 0
}

func (s *Records) RecoverSandboxSession(threadID string, id uint) (sandboxrecord.SoloRecoverySession, error) {
	var row models.SoloSession
	if err := s.connection().Where("id = ? AND sandbox_id = ?", threadID, id).First(&row).Error; err != nil {
		return sandboxrecord.SoloRecoverySession{}, err
	}
	return sandboxrecord.SoloRecoverySession{
		Status: row.Status, Language: row.Language(), AppliedModelSet: row.AppliedModelSet, AppliedModelID: row.AppliedModelID,
		InitialModelID: row.InitialModelID, AppliedReasoningEffort: row.AppliedReasoningEffort, AppliedServiceTier: row.AppliedServiceTier,
	}, nil
}

func (s *Records) MarkSandboxSessionReset(id uint) {
	s.connection().Model(&models.SoloSession{}).Where("sandbox_id = ?", id).Update("session_context_pending", true)
}

type manualStopKey struct{}

// WithManualStop carries the accepted session version through the shared
// reclaim path. A direct sandbox reclaim has no pending Solo request.
func (s *Records) WithManualStop(ctx context.Context, row *models.SoloSession) context.Context {
	return context.WithValue(ctx, manualStopKey{}, models.SoloSession{
		ID: row.ID, UserID: row.UserID, SandboxID: row.SandboxID, Restarts: row.Restarts,
		LastActiveAt: row.LastActiveAt, Status: models.SoloStatusStopping,
	})
}

// PrepareManualSandboxStop validates an accepted stop before touching the
// guest. A nil confirmation means a peer already settled that request.
// A direct sandbox stop captures its own version here instead.
func (s *Records) PrepareManualSandboxStop(ctx context.Context, id uint) (func() bool, error) {
	var row models.SoloSession
	q := s.db.For(ctx)
	stop, requested := ctx.Value(manualStopKey{}).(models.SoloSession)
	if requested {
		q = sessionVersion(q, &stop).Where("sandbox_id = ?", id)
	} else {
		q = q.Where("sandbox_id = ? AND status IN ?", id, []models.SoloStatus{models.SoloStatusRunning, models.SoloStatusStopping})
	}
	result := q.Select("id", "user_id", "sandbox_id", "restarts", "status", "last_active_at").Find(&row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		if requested {
			return nil, nil
		}
		// A direct sandbox reclaim is also valid without a session.
		return func() bool { return false }, nil
	}
	return func() bool {
		confirmed := sessionVersion(s.db.For(ctx), &row).
			Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
		return confirmed.Error == nil && confirmed.RowsAffected > 0
	}, nil
}

// HoldsMCPScope reports whether the recorded session still owns the live resident.
func (s *Records) HoldsMCPScope(threadID string, sandboxID uint, profile string) bool {
	var sessions int64
	err := s.connection().Model(&models.SoloSession{}).
		Where("id = ? AND sandbox_id = ? AND agent_name = ? AND status IN ?", threadID, sandboxID, profile,
			[]models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning, models.SoloStatusStopping}).
		Count(&sessions).Error
	return err == nil && sessions > 0
}

// RecoverySessionStatus reads the exact saved session ID attached to a guest.
func (s *Records) RecoverySessionStatus(threadID string, sandboxID uint) (models.SoloStatus, error) {
	var session models.SoloSession
	err := s.connection().Select("status").First(&session, "id = ? AND sandbox_id = ?", threadID, sandboxID).Error
	return session.Status, err
}

func (s *Records) MarkSandboxResumeContext(id uint) {
	s.connection().Model(&models.SoloSession{}).Where("sandbox_id = ?", id).Update("resume_context_pending", true)
}
