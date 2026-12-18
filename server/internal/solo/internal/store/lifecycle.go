package store

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

func (s *Records) SaveSoloCloseError(id, message string) {
	s.connection().Model(&models.SoloSession{}).Where("id = ?", id).Update("error", message)
}

// TransitionChat changes a specific session incarnation. Concurrent closes
// cannot disable a later restart, even when it uses the same sandbox.
func (s *Records) TransitionChat(old, next *models.SoloSession) (bool, error) {
	now := time.Now()
	values := map[string]any{"status": next.Status, "tool_token": next.ToolToken, "chat_id": next.ChatID, "sandbox_id": next.SandboxID, "error": "", "closed_at": nil, "last_active_at": now, "restarts": next.Restarts}
	if next.Status == models.SoloStatusClosed {
		values["closed_at"] = now
	}
	result := s.connection().Model(&models.SoloSession{}).Where("id = ? AND chat_id = ? AND status = ? AND restarts = ?", old.ID, old.ChatID, old.Status, old.Restarts).Updates(values)
	return result.RowsAffected == 1, result.Error
}
