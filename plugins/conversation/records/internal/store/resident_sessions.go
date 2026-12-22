package store

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func (s *Records) ReloadSession(row *api.Session) error {
	return s.connection().First((*conversationschema.Conversation)(row), "id = ?", row.ID).Error
}

func (s *Records) SaveOpeningEnvironment(id string, sources map[string]string) {
	s.connection().Model(&conversationschema.Conversation{ID: id}).Select("EnvSources").
		Updates(&conversationschema.Conversation{EnvSources: sources})
}

// CompleteStartup applies one terminal launch result to exactly the chat
// incarnation that was waiting when the result was observed.
func (s *Records) CompleteStartup(ctx context.Context, row *api.Session, status models.ConversationStatus, message string) (bool, error) {
	result := s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("id = ? AND sandbox_id = ? AND chat_version = ? AND chat_id = ?", row.ID, row.SandboxID, row.ChatVersion, row.ChatID).
		Where("status = ?", models.ConversationStatusStarting).
		Updates(map[string]any{"status": status, "error": message})
	return result.RowsAffected == 1, result.Error
}

// BindOpeningResident records the initial model and sandbox in one update before launch.
func (s *Records) BindOpeningResident(id string, sandboxID uint, configuration, model, effort, tier string) error {
	updates := appliedRoute(configuration, model, effort, tier)
	updates["sandbox_id"], updates["status"], updates["error"] = sandboxID, models.ConversationStatusStarting, ""
	result := s.connection().Model(&conversationschema.Conversation{}).Where("id = ?", id).Updates(updates)
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

func (s *Records) SessionsWithResidentStatus(sandboxID uint, status models.ConversationStatus) []api.Session {
	var rows []conversationschema.Conversation
	s.connection().Where("sandbox_id = ? AND status = ?", sandboxID, status).Find(&rows)
	return sessionsFromRows(rows)
}

func (s *Records) SessionsWithResidentStatuses(sandboxID uint, statuses []models.ConversationStatus) []api.Session {
	var rows []conversationschema.Conversation
	s.connection().Where("sandbox_id = ? AND status IN ?", sandboxID, statuses).Find(&rows)
	return sessionsFromRows(rows)
}

func (s *Records) StartingOrRunningWithResident() []api.Session {
	var rows []conversationschema.Conversation
	s.connection().Where("status IN ? AND sandbox_id <> 0", []models.ConversationStatus{models.ConversationStatusStarting, models.ConversationStatusRunning}).Find(&rows)
	return sessionsFromRows(rows)
}

func (s *Records) MarkResidentGone(row *api.Session, message string) bool {
	result := s.connection().Model(&conversationschema.Conversation{}).
		Where("id = ? AND sandbox_id = ? AND chat_version = ? AND chat_id = ?", row.ID, row.SandboxID, row.ChatVersion, row.ChatID).
		Where("status IN ?", []models.ConversationStatus{models.ConversationStatusStarting, models.ConversationStatusRunning}).
		Updates(map[string]any{"status": models.ConversationStatusError, "sandbox_id": 0, "error": message})
	return result.Error == nil && result.RowsAffected != 0
}

// PrepareRestoredSessions runs before a rebuilt workspace becomes available.
// Session homes live outside the archive. Keep explicit /new and /compact
// requests, including their turn ownership, and leave sidebar ordering alone.
func (s *Records) PrepareRestoredSessions(ctx context.Context, sandboxID uint) error {
	return s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("sandbox_id = ? AND status = ?", sandboxID, models.ConversationStatusRunning).
		Where("context_reset_pending = ? OR context_reset_pending IS NULL", "").
		UpdateColumn("context_reset_pending", models.ContextRestore).Error
}
