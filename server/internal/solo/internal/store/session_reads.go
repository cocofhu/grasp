package store

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/cocofhu/grasp/internal/acpchunk"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/solo/api"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

type Records struct {
	db        database.Handle
	turnGuard func(*gorm.DB, string, string, string) (bool, error)
}

func NewRecords(db *gorm.DB) *Records { return &Records{db: database.NewHandle(db)} }

// connection retains the supplied GORM session for the existing store methods.
func (s *Records) connection() *gorm.DB { return s.db.Connection() }

// CountActiveForPlatform counts opening sessions and sessions with an executing turn.
func (s *Records) CountActiveForPlatform(ctx context.Context) (int64, error) {
	var count int64
	err := s.connection().WithContext(ctx).Model(&models.SoloSession{}).
		Where("status = ? OR (status = ? AND EXISTS (SELECT 1 FROM chat_pending_turns pending WHERE pending.surface = ? AND pending.session_key = solo_sessions.id AND pending.started = ?))",
			models.SoloStatusStarting, models.SoloStatusRunning, api.PendingTurnSurface, true).
		Count(&count).Error
	return count, err
}

func (s *Records) Load(id string) (*models.SoloSession, error) {
	var row models.SoloSession
	if err := s.connection().Where("id = ?", strings.TrimSpace(id)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperr.New(http.StatusNotFound, apperr.SessionNotFound, "solo session not found", nil)
		}
		return nil, err
	}
	return &row, nil
}

// Require loads a session owned by user.
func (s *Records) Require(id, user string) (*models.SoloSession, error) {
	row, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	if row.UserID != user {
		return nil, apperr.New(http.StatusNotFound, apperr.SessionNotFound, "solo session not found", nil)
	}
	return row, nil
}

// SessionLanguage returns the saved language, defaulting independently of the
// reads that require a session owner.
func (s *Records) SessionLanguage(id string) lang.Tag {
	var row models.SoloSession
	if id == "" || s.connection().Select("agent_language").First(&row, "id = ?", id).Error != nil {
		return lang.Default
	}
	return row.Language()
}

// Messages returns the persisted history in order.
func (s *Records) Messages(id, user string) ([]models.SoloMessage, error) {
	if _, err := s.Require(id, user); err != nil {
		return nil, err
	}
	var rows []models.SoloMessage
	err := s.connection().Where("session_id = ?", id).Order("created_at asc").Find(&rows).Error
	foldSavedReplies(rows)
	return rows, err
}

// ReadMessagePage reads at most limit messages that precede the message before
// (the latest ones when before is empty). A page does not open on a reply
// whose user message is older, so a turn stays on one page. An unknown before
// has nothing older.
func (s *Records) ReadMessagePage(id, user, before string, limit int) ([]models.SoloMessage, bool, error) {
	empty := []models.SoloMessage{}
	if _, err := s.Require(id, user); err != nil {
		return empty, false, err
	}
	limit = min(max(limit, 2), soloMessagePageMax)
	q := s.connection().Where("session_id = ?", id)
	if before != "" {
		var anchor models.SoloMessage
		if err := s.connection().Select("id", "created_at").Where("session_id = ? AND id = ?", id, before).Limit(1).Find(&anchor).Error; err != nil || anchor.ID == "" {
			return empty, false, err
		}
		q = q.Where("created_at < ? OR (created_at = ? AND id < ?)", anchor.CreatedAt, anchor.CreatedAt, anchor.ID)
	}
	var rows []models.SoloMessage
	if err := q.Order("created_at desc, id desc").Limit(limit + 1).Find(&rows).Error; err != nil {
		return empty, false, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	slices.Reverse(rows)
	if hasMore && len(rows) > 1 && rows[0].Role == models.SoloMessageRoleAssistant {
		rows = rows[1:]
	}
	foldSavedReplies(rows)
	return rows, hasMore, nil
}

// soloMessagePageMax bounds one history page.
const soloMessagePageMax = 100

// soloLegacyEventCap is how many frames a reply kept before timelines were
// saved whole; a reply with exactly this many lost the rest.
const soloLegacyEventCap = 6000

// foldSavedReplies folds the text chunks of replies saved one frame per chunk.
func foldSavedReplies(rows []models.SoloMessage) {
	for i := range rows {
		if len(rows[i].Events) == 0 {
			continue
		}
		rows[i].EventsTruncated = len(rows[i].Events) == soloLegacyEventCap
		rows[i].Events = acpchunk.FoldEvents(rows[i].Events)
	}
}

// MessageHasAttachment checks the attachment against the specific persisted
// message in the caller's already authorized Solo session.
func (s *Records) MessageHasAttachment(sessionID, messageID, ref string) bool {
	var message models.SoloMessage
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
	var message models.SoloMessage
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
			return soloSourceRank(out[i].Source) < soloSourceRank(out[j].Source)
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

func soloSourceRank(src envauth.EnvSource) int {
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
	msg := models.SoloMessage{ID: uuid.NewString(), SessionID: id, Role: models.SoloMessageRoleSystem, Content: prompts.Text(s.SessionLanguage(id), key, args)}
	if err := s.connection().Create(&msg).Error; err != nil {
		log.Warn().Err(err).Str("session", id).Msg("solo system message persist failed")
	}
}

func (s *Records) messageCount(id string) int64 {
	var count int64
	s.connection().Model(&models.SoloMessage{}).Where("session_id = ? AND role <> ?", id, "system").Count(&count)
	return count
}

func (s *Records) HasDialogue(id string) bool { return s.messageCount(id) > 0 }

// ListOwned always includes active sessions. The history limit is independent
// so archiving a large workspace cannot evict another project's live chats.
func (s *Records) ListOwned(user string, activeOnly bool) ([]models.SoloSession, error) {
	db := s.db.For(context.Background())
	active := []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning, models.SoloStatusStopping, models.SoloStatusStopped}
	q := db.Where("user_id = ?", user)
	if activeOnly {
		q = q.Where("status IN ?", active)
	} else {
		// MySQL needs a derived table around a limited IN subquery.
		recent := db.Model(&models.SoloSession{}).Select("id").Where("user_id = ? AND status NOT IN ?", user, active).Order("updated_at DESC, id").Limit(200)
		q = q.Where("(status IN ? OR id IN (?))", active, db.Table("(?) AS history", recent).Select("id"))
	}
	var rows []models.SoloSession
	err := q.Order("updated_at DESC, id").Find(&rows).Error
	return rows, err
}
