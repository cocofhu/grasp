package store

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversation/api"
	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

type Records struct {
	db        database.Handle
	turnGuard func(*gorm.DB, string, string, string) error
}

func NewRecords(db *gorm.DB) *Records { return &Records{db: database.NewHandle(db)} }

// connection preserves the supplied GORM session for operations without a request context.
func (s *Records) connection() *gorm.DB { return s.db.For(context.Background()) }

// CountActiveForPlatform counts opening sessions and sessions with an executing turn.
func (s *Records) CountActiveForPlatform(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("status = ? OR (status = ? AND EXISTS (SELECT 1 FROM chat_pending_turns pending WHERE pending.session_id = conversations.id AND pending.started = ?))",
			models.ConversationStatusStarting, models.ConversationStatusRunning, true).
		Count(&count).Error
	return count, err
}

// SubscriptionVersion reads only the change markers for an already authorized viewer.
func (s *Records) SubscriptionVersion(ctx context.Context, id string) (*api.Session, error) {
	var row conversationschema.Conversation
	err := s.db.For(ctx).WithContext(ctx).Select("history_revision", "chat_version", "status", "sandbox_id", "workspace_deleted",
		"current_configuration_id", "current_model_id", "current_reasoning_effort", "current_service_tier").
		Take(&row, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return (*api.Session)(&row), err
}

func (s *Records) Load(id string) (*api.Session, error) {
	var row conversationschema.Conversation
	if err := s.connection().Where("id = ?", strings.TrimSpace(id)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperr.New(http.StatusNotFound, apperr.SessionNotFound, "conversation not found", nil)
		}
		return nil, err
	}
	return (*api.Session)(&row), nil
}

// Require loads a session owned by user.
func (s *Records) Require(id, user string) (*api.Session, error) {
	row, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	if row.UserID != user {
		return nil, apperr.New(http.StatusNotFound, apperr.SessionNotFound, "conversation not found", nil)
	}
	return row, nil
}

// SessionLanguage returns the saved language, defaulting independently of the
// reads that require a session owner.
func (s *Records) SessionLanguage(id string) lang.Tag {
	var row conversationschema.Conversation
	if id == "" || s.connection().Select("agent_language").First(&row, "id = ?", id).Error != nil {
		return lang.Default
	}
	return row.Language()
}

// Messages returns the persisted history in order.
func (s *Records) Messages(id, user string) ([]conversationschema.ConversationMessage, error) {
	if _, err := s.Require(id, user); err != nil {
		return nil, err
	}
	var rows []conversationschema.ConversationMessage
	err := s.connection().Where("session_id = ?", id).Order("created_at asc").Find(&rows).Error
	return rows, err
}

// ReadMessagePage reads at most limit messages that precede the message before
// (the latest ones when before is empty). A page does not open on a reply
// whose user message is older, so a turn stays on one page. An unknown before
// has nothing older.
func (s *Records) ReadMessagePage(id, user, before string, limit int) ([]conversationschema.ConversationMessage, bool, error) {
	empty := []conversationschema.ConversationMessage{}
	if _, err := s.Require(id, user); err != nil {
		return empty, false, err
	}
	limit = min(max(limit, 2), conversationMessagePageMax)
	q := s.connection().Where("session_id = ?", id)
	if before != "" {
		var anchor conversationschema.ConversationMessage
		if err := s.connection().Select("id", "created_at").Where("session_id = ? AND id = ?", id, before).Limit(1).Find(&anchor).Error; err != nil || anchor.ID == "" {
			return empty, false, err
		}
		q = q.Where("created_at < ? OR (created_at = ? AND id < ?)", anchor.CreatedAt, anchor.CreatedAt, anchor.ID)
	}
	var rows []conversationschema.ConversationMessage
	if err := q.Order("created_at desc, id desc").Limit(limit + 1).Find(&rows).Error; err != nil {
		return empty, false, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	slices.Reverse(rows)
	if hasMore && len(rows) > 1 && rows[0].Role == models.ConversationMessageRoleAssistant {
		rows = rows[1:]
	}
	return rows, hasMore, nil
}

// conversationMessagePageMax bounds one history page.
const conversationMessagePageMax = 100

// MessageHasAttachment checks the attachment against the specific persisted
// message in the caller's already authorized Conversation.
func (s *Records) MessageHasAttachment(sessionID, messageID, ref string) bool {
	var message conversationschema.ConversationMessage
	if s.connection().Select("images").Where("session_id = ? AND id = ?", sessionID, messageID).First(&message).Error != nil {
		return false
	}
	for _, image := range message.Images {
		if image.Ref == ref {
			return true
		}
	}
	return false
}

// PreviewMessageAttachments reads attachments explicitly submitted to the shared chat.
func (s *Records) PreviewMessageAttachments(sessionID, messageID string) []models.PromptImage {
	var message conversationschema.ConversationMessage
	if s.connection().Select("images").Where("session_id = ? AND id = ? AND preview_shared = ?", sessionID, messageID, true).First(&message).Error != nil {
		return nil
	}
	return message.Images
}

// Env returns the injected env keys and their sources (never values).
func (s *Records) Env(id, user string) ([]api.EnvEntry, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	out := make([]api.EnvEntry, 0, len(row.EnvSources))
	for k, src := range row.EnvSources {
		out = append(out, api.EnvEntry{Key: k, Source: envauth.EnvSource(src)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return conversationSourceRank(out[i].Source) < conversationSourceRank(out[j].Source)
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

func conversationSourceRank(src envauth.EnvSource) int {
	switch src {
	case envauth.EnvSourceCredential:
		return 0
	case envauth.EnvSourceRepository:
		return 1
	case envauth.EnvSourceAgent:
		return 2
	case envauth.EnvSourcePlatform:
		return 3
	case envauth.EnvSourceSystem:
	}
	return 4
}

// AppendSystem records a platform notice in the session's language.
func (s *Records) AppendSystem(id string, key prompts.Key, args prompts.Args) {
	msg := conversationschema.ConversationMessage{ID: uuid.NewString(), SessionID: id, Role: models.ConversationMessageRoleSystem, Content: prompts.Text(s.SessionLanguage(id), key, args)}
	if err := s.connection().Transaction(func(tx *gorm.DB) error {
		if err := advanceHistory(tx, id); err != nil {
			return err
		}
		return tx.Create(&msg).Error
	}); err != nil {
		log.Warn().Err(err).Str("session", id).Msg("conversation system message persist failed")
	}
}

func (s *Records) messageCount(id string) int64 {
	var count int64
	s.connection().Model(&conversationschema.ConversationMessage{}).Where("session_id = ? AND role <> ?", id, "system").Count(&count)
	return count
}

func (s *Records) HasDialogue(id string) bool { return s.messageCount(id) > 0 }

// ListOwned always includes active sessions. The history limit is independent
// so archiving a large workspace cannot evict another project's live chats.
func (s *Records) ListOwned(user string, activeOnly bool) ([]api.Session, error) {
	db := s.db.For(context.Background())
	active := []models.ConversationStatus{models.ConversationStatusStarting, models.ConversationStatusRunning, models.ConversationStatusClosing}
	q := db.Where("user_id = ?", user)
	if activeOnly {
		q = q.Where("status IN ?", active)
	} else {
		// MySQL needs a derived table around a limited IN subquery.
		recent := db.Model(&conversationschema.Conversation{}).Select("id").Where("user_id = ? AND status NOT IN ?", user, active).Order("updated_at DESC, id").Limit(200)
		q = q.Where("(status IN ? OR id IN (?))", active, db.Table("(?) AS history", recent).Select("id"))
	}
	var rows []conversationschema.Conversation
	err := q.Order("updated_at DESC, id").Find(&rows).Error
	return sessionsFromRows(rows), err
}

func sessionsFromRows(rows []conversationschema.Conversation) []api.Session {
	if rows == nil {
		return nil
	}
	sessions := make([]api.Session, len(rows))
	for i := range rows {
		sessions[i] = api.Session(rows[i])
	}
	return sessions
}
