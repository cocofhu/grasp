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
	"gorm.io/gorm/clause"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type Records struct {
	db         database.Handle
	retireTurn func(*gorm.DB, string, string) error
	turnGuard  func(*gorm.DB, string, string, string) error
}

func NewRecords(db *gorm.DB) *Records { return &Records{db: database.NewHandle(db)} }

// connection preserves the supplied GORM session for operations without a request context.
func (s *Records) connection() *gorm.DB { return s.db.For(context.Background()) }

// CountActiveForPlatform counts opening sessions and sessions with an executing turn.
func (s *Records) CountActiveForPlatform(ctx context.Context, startedSessionIDs clause.Expression) (int64, error) {
	var count int64
	err := s.db.For(ctx).WithContext(ctx).Model(&conversationschema.Conversation{}).
		Where("status = ? OR (status = ? AND id IN ?)", sessionstate.Starting, sessionstate.Running, startedSessionIDs).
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
	return loadSession(s.connection(), id)
}

func (s *Records) LoadContext(ctx context.Context, id string) (*api.Session, error) {
	return loadSession(s.db.For(ctx).WithContext(ctx), id)
}

func loadSession(db *gorm.DB, id string) (*api.Session, error) {
	var row conversationschema.Conversation
	if err := db.Where("id = ?", strings.TrimSpace(id)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperr.New(http.StatusNotFound, conversationcodes.SessionNotFound, "conversation not found", nil)
		}
		return nil, err
	}
	return (*api.Session)(&row), nil
}

// Require loads a session owned by user.
func (s *Records) Require(id, user string) (*api.Session, error) {
	row, err := loadSession(ownedSessions(s.connection(), user), id)
	if err != nil {
		return nil, err
	}
	// A case-insensitive database collation may also match another spelling.
	if row.UserID != user {
		return nil, apperr.New(http.StatusNotFound, conversationcodes.SessionNotFound, "conversation not found", nil)
	}
	return row, nil
}

// Messages returns the persisted history in order.
func (s *Records) Messages(id, user string) ([]conversationschema.ConversationMessage, error) {
	if _, err := s.Require(id, user); err != nil {
		return nil, err
	}
	var rows []conversationschema.ConversationMessage
	err := publishedMessages(s.connection()).Where("session_id = ?", id).Order("sequence asc").Find(&rows).Error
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
	q := publishedMessages(s.connection()).Where("session_id = ?", id)
	if before != "" {
		var anchor conversationschema.ConversationMessage
		if err := publishedMessages(s.connection()).Select("id", "sequence").Where("session_id = ? AND id = ?", id, before).Limit(1).Find(&anchor).Error; err != nil || anchor.ID == "" {
			return empty, false, err
		}
		q = q.Where("sequence < ?", anchor.Sequence)
	}
	var rows []conversationschema.ConversationMessage
	if err := q.Order("sequence desc").Limit(limit + 1).Find(&rows).Error; err != nil {
		return empty, false, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	slices.Reverse(rows)
	if hasMore && len(rows) > 1 && rows[0].Role == messageapi.ConversationMessageRoleAssistant {
		rows = rows[1:]
	}
	if messageapi.IsProjectChat(id) && len(rows) > 0 {
		if err := s.attachSenders(id, rows); err != nil {
			return nil, false, err
		}
	}
	return rows, hasMore, nil
}

// conversationMessagePageMax bounds one history page.
const conversationMessagePageMax = 100

// MessageHasAttachment checks the attachment against the specific persisted
// message in the caller's already authorized Conversation.
func (s *Records) MessageHasAttachment(sessionID, messageID, ref string) bool {
	var message conversationschema.ConversationMessage
	if publishedMessages(s.connection()).Select("images").Where("session_id = ? AND id = ?", sessionID, messageID).First(&message).Error != nil {
		return false
	}
	for _, image := range message.Images {
		if image.Ref == ref {
			return true
		}
	}
	return false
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

// AppendSystem records a platform notice in the conversation.
func (s *Records) AppendSystem(id string, key i18n.Key, args i18n.Args) {
	msg := conversationschema.ConversationMessage{ID: uuid.NewString(), SessionID: id, Role: messageapi.ConversationMessageRoleSystem, Content: i18n.Text(i18n.EN, key, args)}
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
	publishedMessages(s.connection()).Model(&conversationschema.ConversationMessage{}).Where("session_id = ? AND role <> ?", id, messageapi.ConversationMessageRoleSystem).Count(&count)
	return count
}

func (s *Records) HasDialogue(id string) bool { return s.messageCount(id) > 0 }

// ListOwned always includes active sessions. The history limit is independent
// so archiving a large workspace cannot evict another project's live chats.
func (s *Records) ListOwned(user string, activeOnly bool) ([]api.Session, error) {
	return s.ListVisible(context.Background(), user, activeOnly, nil)
}

// ListVisible applies all of the actor's project grants before limiting history.
// Pair every project with its owner, including in the derived MySQL subquery.
func (s *Records) ListVisible(ctx context.Context, user string, activeOnly bool, shared map[string]string) ([]api.Session, error) {
	db := s.db.For(ctx).WithContext(ctx)
	visible := func() *gorm.DB {
		if user == "" || len(shared) == 0 {
			return ownedSessions(db, user)
		}
		pairs := make([][]any, 0, len(shared))
		for project, owner := range shared {
			if project != "" && owner != "" {
				pairs = append(pairs, []any{project, owner})
			}
		}
		if len(pairs) == 0 {
			return ownedSessions(db, user)
		}
		return db.Model(&conversationschema.Conversation{}).Where("(user_id = ? OR (id LIKE ? AND (project_id, user_id) IN ?))", user, messageapi.ProjectIDPrefix+"%", pairs)
	}
	active := []sessionstate.Status{sessionstate.Starting, sessionstate.Running, sessionstate.Closing}
	q := visible()
	if activeOnly {
		q = q.Where("status IN ?", active)
	} else {
		// MySQL needs a derived table around a limited IN subquery.
		recent := visible().Select("id").Where("status NOT IN ?", active).
			Order("updated_at DESC, id").Limit(200)
		q = q.Where("(status IN ? OR id IN (?))", active, db.Table("(?) AS history", recent).Select("id"))
	}
	var rows []conversationschema.Conversation
	err := q.Order("updated_at DESC, id").Find(&rows).Error
	// Exact-match the keys even on case-insensitive database collations.
	rows = slices.DeleteFunc(rows, func(r conversationschema.Conversation) bool {
		return r.UserID != user && (r.UserID == "" || !messageapi.IsProjectChat(r.ID) || shared[r.ProjectID] != r.UserID)
	})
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

// attachSenders reads authors only for messages on the authorized page.
func (s *Records) attachSenders(id string, rows []conversationschema.ConversationMessage) error {
	index := make(map[string]int)
	ids := make([]string, 0, len(rows))
	for i := range rows {
		if rows[i].Role == messageapi.ConversationMessageRoleUser {
			index[rows[i].ID] = i
			ids = append(ids, rows[i].ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var authors []conversationschema.ConversationSender
	if err := s.connection().Where("session_id = ? AND message_id IN ?", id, ids).Find(&authors).Error; err != nil {
		return err
	}
	for _, v := range authors {
		if i, ok := index[v.MessageID]; ok && v.SessionID == id {
			rows[i].Sender = v.Username
		}
	}
	return nil
}
