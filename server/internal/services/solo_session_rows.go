package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/acpchunk"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/solo/workspaceowner"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// soloRows is the record owner used by the Solo application.
type soloRows struct {
	db *gorm.DB
}

// SoloEnvEntry is one injected env key and where it came from.
type SoloEnvEntry struct {
	Key    string    `json:"key"`
	Source EnvSource `json:"source"`
}

func (s *soloRows) load(id string) (*models.SoloSession, error) {
	var row models.SoloSession
	if err := s.db.Where("id = ?", strings.TrimSpace(id)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, soloErr(http.StatusNotFound, apperr.SessionNotFound, "solo session not found")
		}
		return nil, err
	}
	return &row, nil
}

// Require loads a session owned by user.
func (s *soloRows) Require(id, user string) (*models.SoloSession, error) {
	row, err := s.load(id)
	if err != nil {
		return nil, err
	}
	if row.UserID != user {
		return nil, soloErr(http.StatusNotFound, apperr.SessionNotFound, "solo session not found")
	}
	return row, nil
}

// soloSessionLanguage is the language of Solo session id.
func soloSessionLanguage(db *gorm.DB, id string) lang.Tag {
	var row models.SoloSession
	if id == "" || db.Select("agent_language").First(&row, "id = ?", id).Error != nil {
		return lang.Default
	}
	return row.Language()
}

func (s *soloRows) sessionLanguage(id string) lang.Tag { return soloSessionLanguage(s.db, id) }

func (s *soloRows) deleteSessionRows(ctx context.Context, id string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&models.SoloMessage{}, "session_id = ?", id).Error; err != nil {
			return err
		}
		if err := workspacechanges.Deletion(tx, workspaceowner.Lock).DeleteOwner(ctx, changesapi.SoloOwner, id); err != nil {
			return err
		}
		return tx.Delete(&models.SoloSession{}, "id = ?", id).Error
	})
}

// Messages returns the persisted history in order.
func (s *soloRows) Messages(id, user string) ([]models.SoloMessage, error) {
	if _, err := s.Require(id, user); err != nil {
		return nil, err
	}
	var rows []models.SoloMessage
	err := s.db.Where("session_id = ?", id).Order("created_at asc").Find(&rows).Error
	foldSavedReplies(rows)
	return rows, err
}

// SoloMessagePage is one page of a session's history, oldest first.
type SoloMessagePage struct {
	Messages []models.SoloMessage `json:"messages"`
	// HasMore reports older messages before the page.
	HasMore bool `json:"hasMore"`
}

// MessagePage reads at most limit messages that precede the message before
// (the latest ones when before is empty). A page does not open on a reply
// whose user message is older, so a turn stays on one page. An unknown before
// has nothing older.
func (s *soloRows) MessagePage(id, user, before string, limit int) (SoloMessagePage, error) {
	page := SoloMessagePage{Messages: []models.SoloMessage{}}
	if _, err := s.Require(id, user); err != nil {
		return page, err
	}
	limit = min(max(limit, 2), soloMessagePageMax)
	q := s.db.Where("session_id = ?", id)
	if before != "" {
		var anchor models.SoloMessage
		if err := s.db.Select("id", "created_at").Where("session_id = ? AND id = ?", id, before).Limit(1).Find(&anchor).Error; err != nil || anchor.ID == "" {
			return page, err
		}
		q = q.Where("created_at < ? OR (created_at = ? AND id < ?)", anchor.CreatedAt, anchor.CreatedAt, anchor.ID)
	}
	var rows []models.SoloMessage
	if err := q.Order("created_at desc, id desc").Limit(limit + 1).Find(&rows).Error; err != nil {
		return page, err
	}
	if len(rows) > limit {
		page.HasMore = true
		rows = rows[:limit]
	}
	slices.Reverse(rows)
	if page.HasMore && len(rows) > 1 && rows[0].Role == models.SoloMessageRoleAssistant {
		rows = rows[1:]
	}
	foldSavedReplies(rows)
	page.Messages = rows
	return page, nil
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
func (s *soloRows) MessageHasAttachment(sessionID, messageID, ref string) bool {
	var message models.SoloMessage
	if s.db.Select("images").Where("session_id = ? AND id = ?", sessionID, messageID).First(&message).Error != nil {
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
func (s *soloRows) PreviewMessageAttachments(sessionID, messageID string) []models.PromptImage {
	var message models.SoloMessage
	if s.db.Select("images").Where("session_id = ? AND id = ? AND preview_shared = ?", sessionID, messageID, true).First(&message).Error != nil {
		return nil
	}
	return message.Images
}

// Env returns the injected env keys and their sources (never values).
func (s *soloRows) Env(id, user string) ([]SoloEnvEntry, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, err
	}
	out := make([]SoloEnvEntry, 0, len(row.EnvSources))
	for k, src := range row.EnvSources {
		out = append(out, SoloEnvEntry{Key: k, Source: EnvSource(src)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return soloSourceRank(out[i].Source) < soloSourceRank(out[j].Source)
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

func soloSourceRank(src EnvSource) int {
	switch src {
	case EnvSourceCredential:
		return 0
	case EnvSourceProject:
		return 1
	case EnvSourceAgent:
		return 2
	case EnvSourcePlatform:
		return 3
	case EnvSourceSystem:
	}
	return 4
}

// appendSystem records a platform notice in the session's language.
func (s *soloRows) appendSystem(id string, key prompts.Key, args prompts.Args) {
	msg := models.SoloMessage{ID: uuid.NewString(), SessionID: id, Role: models.SoloMessageRoleSystem, Content: prompts.Text(s.sessionLanguage(id), key, args)}
	if err := s.db.Create(&msg).Error; err != nil {
		log.Warn().Err(err).Str("session", id).Msg("solo system message persist failed")
	}
}

func (s *soloRows) messageCount(id string) int64 {
	var count int64
	s.db.Model(&models.SoloMessage{}).Where("session_id = ? AND role <> ?", id, "system").Count(&count)
	return count
}

func (s *soloRows) hasDialogue(id string) bool { return s.messageCount(id) > 0 }

// SoloPreviewMessage carries the stored values used by the shared transcript.
type SoloPreviewMessage struct {
	ID            string
	Role          models.SoloMessageRole
	Content       string
	Status        models.SoloMessageStatus
	CreatedAt     time.Time
	Annotations   []models.ReactAnnotation
	Images        []models.PromptImage
	References    []models.MessageReference
	Events        []json.RawMessage
	Execution     *models.ChatExecution
	Usage         *models.TokenUsage
	UsageByModel  models.TokenUsageByModel
	DurationMs    int64
	PreviewShared bool
}

func (s *soloRows) previewMessages(id, user string) ([]SoloPreviewMessage, error) {
	rows, err := s.Messages(id, user)
	if rows == nil {
		return nil, err
	}
	out := make([]SoloPreviewMessage, 0, len(rows))
	for _, row := range rows {
		out = append(out, SoloPreviewMessage{
			ID: row.ID, Role: row.Role, Content: row.Content, Status: row.Status, CreatedAt: row.CreatedAt,
			Annotations: row.Annotations, Images: row.Images, References: row.References, Events: row.Events,
			Execution: row.Execution, Usage: row.Usage, UsageByModel: row.UsageByModel, DurationMs: row.DurationMs,
			PreviewShared: row.PreviewShared,
		})
	}
	return out, err
}
