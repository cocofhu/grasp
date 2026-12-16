package store

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/models"
)

// WorkflowKeepAlive reads the current idle policy for a page of bound runs.
// Check both sides of each binding before returning any session preference.
func (s *Records) WorkflowKeepAlive(ctx context.Context, sessions map[string]string) (map[string]bool, error) {
	ids := make([]string, 0, len(sessions))
	for id := range sessions {
		ids = append(ids, id)
	}
	var rows []models.SoloSession
	if err := s.db.For(ctx).Select("id", "run_id", "keep_alive").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row.RunID != nil && *row.RunID == sessions[row.ID] {
			result[*row.RunID] = row.KeepAlive
		}
	}
	return result, nil
}

// WorkflowSession looks up the unique session for a run.
func (s *Records) WorkflowSession(ctx context.Context, runID string) (*models.SoloSession, error) {
	var row models.SoloSession
	err := s.db.For(ctx).Take(&row, "run_id = ?", runID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *Records) OpenWorkflowSession(ctx context.Context, row *models.SoloSession) (*models.SoloSession, error) {
	db := s.db.For(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "run_id"}}, DoNothing: true})
	if err := db.Create(row).Error; err != nil {
		return nil, err
	}
	return s.WorkflowSession(ctx, *row.RunID)
}

// BindWorkflowResident leaves an existing binding and its session status
// intact when another opener reaches the same resident reservation.
func (s *Records) BindWorkflowResident(ctx context.Context, id string, sandboxID uint, expected models.SoloStatus) (bool, error) {
	result := s.db.For(ctx).Model(&models.SoloSession{}).
		Where("id = ? AND run_id IS NOT NULL AND sandbox_id = ? AND status = ?", id, 0, expected).
		Updates(map[string]any{"sandbox_id": sandboxID, "status": models.SoloStatusStarting, "error": ""})
	return result.RowsAffected != 0, result.Error
}

// WorkflowReply reads an exact terminal reply, including one saved just
// before a process lost its opportunity to settle the delivery receipt.
func (s *Records) WorkflowReply(ctx context.Context, sessionID, turnID string) (*models.SoloMessage, error) {
	var reply models.SoloMessage
	err := s.db.For(ctx).Take(&reply, "id = ? AND session_id = ? AND role = ? AND status IN ?",
		"reply:"+turnID, sessionID, models.SoloMessageRoleAssistant,
		[]models.SoloMessageStatus{models.SoloMessageStatusOK, models.SoloMessageStatusFailed, models.SoloMessageStatusStopped}).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &reply, nil
}
