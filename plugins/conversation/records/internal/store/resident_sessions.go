package store

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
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
func (s *Records) CompleteStartup(ctx context.Context, row *api.Session, status sessionstate.Status, message string) (bool, error) {
	var closedAt any
	if status == sessionstate.Error {
		closedAt = sqlutil.WallTime(s.db.For(ctx))
	}
	result := s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("id = ? AND sandbox_id = ? AND chat_version = ? AND chat_id = ?", row.ID, row.SandboxID, row.ChatVersion, row.ChatID).
		Where("status = ?", sessionstate.Starting).
		Updates(map[string]any{"status": status, "error": message, "closed_at": closedAt})
	return result.RowsAffected == 1, result.Error
}

// BindOpeningResident records the initial model and sandbox in one update before launch.
func (s *Records) BindOpeningResident(id string, sandboxID uint, configuration, model, effort, tier string) error {
	updates := appliedRoute(configuration, model, effort, tier)
	updates["closed_at"] = nil
	updates["sandbox_id"], updates["status"], updates["error"] = sandboxID, sessionstate.Starting, ""
	result := s.connection().Model(&conversationschema.Conversation{}).Where("id = ?", id).Updates(updates)
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

func (s *Records) SessionsWithResidentStatus(sandboxID uint, status sessionstate.Status) []api.Session {
	var rows []conversationschema.Conversation
	s.connection().Where("sandbox_id = ? AND status = ?", sandboxID, status).Find(&rows)
	return sessionsFromRows(rows)
}

func (s *Records) SessionsWithResidentStatuses(sandboxID uint, statuses []sessionstate.Status) []api.Session {
	var rows []conversationschema.Conversation
	s.connection().Where("sandbox_id = ? AND status IN ?", sandboxID, statuses).Find(&rows)
	return sessionsFromRows(rows)
}

func (s *Records) StartingOrRunningWithResident() []api.Session {
	var rows []conversationschema.Conversation
	s.connection().Where("status IN ? AND sandbox_id <> 0", []sessionstate.Status{sessionstate.Starting, sessionstate.Running}).Find(&rows)
	return sessionsFromRows(rows)
}

func (s *Records) MarkResidentGone(row *api.Session, message string) bool {
	result := s.connection().Model(&conversationschema.Conversation{}).
		Where("id = ? AND sandbox_id = ? AND chat_version = ? AND chat_id = ?", row.ID, row.SandboxID, row.ChatVersion, row.ChatID).
		Where("status IN ?", []sessionstate.Status{sessionstate.Starting, sessionstate.Running}).
		Updates(map[string]any{"status": sessionstate.Error, "sandbox_id": 0, "error": message, "closed_at": sqlutil.WallTime(s.connection())})
	return result.Error == nil && result.RowsAffected != 0
}

// PrepareRestoredSessions runs before a rebuilt workspace becomes available.
// Session homes live outside the archive. Keep explicit /new and /compact
// requests, including their turn ownership, and leave sidebar ordering alone.
func (s *Records) PrepareRestoredSessions(ctx context.Context, sandboxID uint) error {
	return s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("sandbox_id = ? AND status = ?", sandboxID, sessionstate.Running).
		Where("context_reset_pending = ? OR context_reset_pending IS NULL", "").
		UpdateColumn("context_reset_pending", messageapi.ContextRestore).Error
}
