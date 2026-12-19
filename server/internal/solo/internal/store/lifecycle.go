package store

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

// PendingChatStops retains the incarnation, not just the session ID, so a
// delayed retry cannot terminate a conversation that has since been resumed.
func (s *Records) PendingChatStops(ctx context.Context) ([]api.Session, error) {
	var rows []models.SoloSession
	err := s.db.For(ctx).WithContext(ctx).
		Where("status = ?", models.SoloStatusStopping).Order("updated_at, id").Find(&rows).Error
	return sessionsFromRows(rows), err
}

func (s *Records) SaveSoloCloseError(row *api.Session, message string) error {
	return s.connection().Model(&models.SoloSession{}).
		Where("id = ? AND chat_version = ? AND status = ?", row.ID, row.ChatVersion, models.SoloStatusStopping).
		Update("error", message).Error
}

// TransitionChat changes a specific session incarnation. A resume rotates the
// tool grant without replacing the native conversation or incrementing Restarts.
func (s *Records) TransitionChat(ctx context.Context, old, next *api.Session) (bool, error) {
	now := time.Now()
	values := map[string]any{
		"status": next.Status, "tool_token": next.ToolToken, "chat_id": next.ChatID,
		"sandbox_id": next.SandboxID, "error": "", "closed_at": nil, "last_active_at": now,
		"restarts": next.Restarts, "chat_version": old.ChatVersion + 1, "close_requested": next.CloseRequested,
	}
	if next.Status == models.SoloStatusClosed {
		values["closed_at"] = now
	}
	result := s.db.For(ctx).WithContext(ctx).Model(&models.SoloSession{}).
		Where("id = ? AND chat_id = ? AND status = ? AND restarts = ?", old.ID, old.ChatID, old.Status, old.Restarts).
		Where("chat_version = ? AND tool_token = ? AND sandbox_id = ?", old.ChatVersion, old.ToolToken, old.SandboxID).Updates(values)
	if result.Error != nil || result.RowsAffected != 1 {
		return false, result.Error
	}
	next.ChatVersion = old.ChatVersion + 1
	return true, nil
}
