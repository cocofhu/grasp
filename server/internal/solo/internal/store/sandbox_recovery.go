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

// CompleteSandboxStop finishes the session side of a manual stop after release.
func (s *Records) CompleteSandboxStop(id uint) bool {
	result := s.connection().Model(&models.SoloSession{}).Where("sandbox_id = ? AND status = ?", id, models.SoloStatusStopping).
		Updates(map[string]any{"status": models.SoloStatusStopped, "error": ""})
	return result.Error == nil && result.RowsAffected > 0
}

// SandboxStopPending reports whether a session still needs its resident released.
func (s *Records) SandboxStopPending(id uint) bool {
	var session models.SoloSession
	return s.connection().Where("sandbox_id = ? AND status = ?", id, models.SoloStatusStopping).First(&session).Error == nil
}

// ReconcileSandboxStatus repairs the session side of an interrupted resident transition.
func (s *Records) ReconcileSandboxStatus(id uint, status models.SoloStatus) {
	s.connection().Model(&models.SoloSession{}).Where("sandbox_id = ? AND status IN ?", id,
		[]models.SoloStatus{models.SoloStatusStarting, models.SoloStatusStopping}).Update("status", status)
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

// PrepareManualSandboxStop captures the session before releasing the guest.
// Another instance may finish the stop and resume before confirmation runs.
func (s *Records) PrepareManualSandboxStop(ctx context.Context, id uint) (func() bool, error) {
	var row models.SoloSession
	result := s.db.For(ctx).Select("id", "user_id", "sandbox_id", "restarts", "status", "last_active_at").
		Where("sandbox_id = ? AND status IN ?", id, []models.SoloStatus{models.SoloStatusRunning, models.SoloStatusStopping}).
		Find(&row)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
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
func (s *Records) RecoverySessionStatus(threadID string) (models.SoloStatus, error) {
	var session models.SoloSession
	err := s.connection().First(&session, "id = ?", threadID).Error
	return session.Status, err
}

func (s *Records) MarkSandboxResumeContext(id uint) {
	s.connection().Model(&models.SoloSession{}).Where("sandbox_id = ?", id).Update("resume_context_pending", true)
}
