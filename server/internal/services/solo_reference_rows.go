package services

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/textutil"
	"gorm.io/gorm"
)

func referenceScopeOf(row *models.SoloSession) refapi.Scope {
	if row == nil {
		return refapi.Scope{}
	}
	return refapi.Scope{SessionID: row.ID, UserID: row.UserID, AgentName: row.AgentName, Repos: row.Repos}
}

// prepareReferences validates explicit picks at send time. Solo targets must
// be other sessions of the same user; GitHub targets get one access check with
// the credential the sandbox would use. The snapshot is pinned later, when the
// turn begins.
func (s *SoloService) prepareReferences(ctx context.Context, row *models.SoloSession, inputs []ReferenceInput) ([]models.MessageReference, error) {
	return s.references().Prepare(ctx, referenceScopeOf(row), inputs)
}

func (s *SoloService) prepareSoloReference(scope refapi.Scope, target string) (models.MessageReference, error) {
	if target == scope.SessionID {
		return models.MessageReference{}, soloErr(http.StatusBadRequest, apperr.SelfReference, "a session cannot reference itself")
	}
	var other models.SoloSession
	// Another user's session answers exactly like a missing one.
	if target == "" || s.db.Where("id = ? AND user_id = ?", target, scope.UserID).First(&other).Error != nil {
		return models.MessageReference{}, soloErr(http.StatusNotFound, apperr.ReferenceSessionNotFound, "referenced session not found")
	}
	return models.MessageReference{Kind: models.ReferenceKindSolo, Target: other.ID, Title: other.Title}, nil
}

// pinReferences anchors Solo history when the turn begins, and preserves the
// artifact revision recorded at send time. A target deleted while queued is
// marked and the turn still runs.
func (s *SoloService) pinReferences(row *models.SoloSession, refs []models.MessageReference) []models.MessageReference {
	return s.references().Pin(context.Background(), referenceScopeOf(row), refs)
}

func (s *SoloService) pinSoloReference(_ context.Context, scope refapi.Scope, ref models.MessageReference) models.MessageReference {
	var other models.SoloSession
	if s.db.Where("id = ? AND user_id = ?", ref.Target, scope.UserID).First(&other).Error != nil {
		ref.Error = models.ReferenceErrorDeleted
		return ref
	}
	ref.Title = other.Title
	var last models.SoloMessage
	err := s.db.Where("session_id = ?", other.ID).Order("created_at desc, id desc").First(&last).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		ref.Error = "snapshot_unavailable"
		return ref
	}
	ref.Anchor = last.ID
	if last.ID != "" {
		var count int64
		s.db.Model(&models.SoloMessage{}).Where("session_id = ? AND (created_at < ? OR (created_at = ? AND id <= ?))", other.ID, last.CreatedAt, last.CreatedAt, last.ID).Count(&count)
		ref.Messages = int(count)
	}
	return ref
}

// referenceSummary is the user-requirement brief of a pinned Solo reference.
func (s *SoloService) referenceSummary(l lang.Tag, ref models.MessageReference) string {
	if ref.Anchor == "" {
		return prompts.Text(l, prompts.ReferenceSessionEmpty, nil)
	}
	var anchor models.SoloMessage
	if s.db.Where("id = ?", ref.Anchor).First(&anchor).Error != nil {
		return ""
	}
	var rows []models.SoloMessage
	s.db.Where("session_id = ? AND role = ? AND (created_at < ? OR (created_at = ? AND id <= ?))", ref.Target, "user", anchor.CreatedAt, anchor.CreatedAt, anchor.ID).
		Order("created_at asc, id asc").Find(&rows)
	return renderUserInstructions(l, rows, referenceSummaryBudget, referenceReadTool(ref.ID))
}

// renderReferenceIndex lists references from earlier turns for a CLI that
// starts over, so it can keep reading them.
func (s *SoloService) renderReferenceIndex(l lang.Tag, rows []models.SoloMessage) string {
	var lines []string
	sources := s.references()
	ctx := context.Background()
	for _, row := range rows {
		for _, ref := range row.References {
			display := sources.Describe(ctx, refapi.DisplayRequest{Language: l, Reference: ref, Index: true})
			lines = append(lines, display.Text)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return prompts.Text(l, prompts.ReferenceIndexHeader, nil) + strings.Join(lines, "\n") + "\n\n"
}

const soloReferencePageSize = 20

// SoloReferenceItem is a session candidate. It never carries message text.
type SoloReferenceItem struct {
	Kind         models.ReferenceKind `json:"kind"`
	Target       string               `json:"target"`
	Title        string               `json:"title"`
	Status       models.SoloStatus    `json:"status"`
	LastActiveAt *time.Time           `json:"lastActiveAt,omitempty"`
}

func (s *SoloService) searchSoloReferences(scope refapi.Scope, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	page := max(q.Page, 1)
	db := s.db.Model(&models.SoloSession{}).Select("id", "title", "status", "last_active_at").
		Where("user_id = ? AND id <> ?", scope.UserID, scope.SessionID)
	if term := strings.TrimSpace(q.Query); term != "" {
		match := "title LIKE ? ESCAPE ?"
		if db.Name() == gormDialectPostgres {
			match = `title COLLATE "C" ILIKE ? ESCAPE ?`
		}
		db = db.Where(match, "%"+textutil.EscapeLikePattern(term)+"%", `\`)
	}
	var rows []models.SoloSession
	if err := db.Order("COALESCE(last_active_at, updated_at) desc, id desc").
		Offset((page - 1) * soloReferencePageSize).Limit(soloReferencePageSize + 1).Find(&rows).Error; err != nil {
		return ReferenceSearchResult{}, err
	}
	res := ReferenceSearchResult{Lane: "solo", Source: string(referenceSearchSourceSearch)}
	if len(rows) > soloReferencePageSize {
		rows = rows[:soloReferencePageSize]
		res.NextPage = page + 1
	}
	items := make([]SoloReferenceItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, SoloReferenceItem{Kind: models.ReferenceKindSolo, Target: r.ID, Title: r.Title, Status: r.Status, LastActiveAt: r.LastActiveAt})
	}
	res.Items = items
	return res, nil
}
