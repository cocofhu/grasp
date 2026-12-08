package services

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/history"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

func newSoloReferenceScope(sessionID, userID, agent string, repos []conversationwire.Repository) refapi.Scope {
	return refapi.Scope{SessionID: sessionID, UserID: userID, AgentName: agent, Repos: repos}
}

func (s *SoloService) prepareSoloReference(scope refapi.Scope, target string) (models.MessageReference, error) {
	if target == scope.SessionID {
		return models.MessageReference{}, soloErr(http.StatusBadRequest, apperr.SelfReference, "a session cannot reference itself")
	}
	if target != "" {
		// Another user's session answers exactly like a missing one.
		if other, err := s.ReadReferenceTarget(scope.UserID, target); err == nil {
			return models.MessageReference{Kind: models.ReferenceKindSolo, Target: other.ID, Title: other.Title}, nil
		}
	}
	return models.MessageReference{}, soloErr(http.StatusNotFound, apperr.ReferenceSessionNotFound, "referenced session not found")
}

func (s *SoloService) pinSoloReference(_ context.Context, scope refapi.Scope, ref models.MessageReference) models.MessageReference {
	other, err := s.ReadReferenceTarget(scope.UserID, ref.Target)
	if err != nil {
		ref.Error = models.ReferenceErrorDeleted
		return ref
	}
	ref.Title = other.Title
	anchor, count, err := s.ReadPinnedReferenceAnchor(other.ID)
	if err != nil {
		ref.Error = "snapshot_unavailable"
		return ref
	}
	ref.Anchor = anchor
	if anchor != "" {
		ref.Messages = count
	}
	return ref
}

// referenceSummary is the user-requirement brief of a pinned Solo reference.
func (s *SoloService) referenceSummary(l lang.Tag, ref models.MessageReference) string {
	if ref.Anchor == "" {
		return prompts.Text(l, prompts.ReferenceSessionEmpty, nil)
	}
	instructions, ok := s.ReadReferenceInstructions(ref.Target, ref.Anchor)
	if !ok {
		return ""
	}
	return history.ReferenceInstructions(l, instructions, referenceSummaryBudget, ref.ID)
}

// renderReferenceIndex lists references from earlier turns for an Agent that starts over.
func (s *SoloService) renderReferenceIndex(l lang.Tag, references []models.MessageReference) string {
	var lines []string
	sources := s.references()
	ctx := context.Background()
	for _, ref := range references {
		display := sources.Describe(ctx, refapi.DisplayRequest{Language: l, Reference: ref, Index: true})
		lines = append(lines, display.Text)
	}
	if len(lines) == 0 {
		return ""
	}
	return prompts.Text(l, prompts.ReferenceIndexHeader, nil) + strings.Join(lines, "\n") + "\n\n"
}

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
	rows, err := s.ReadReferenceCandidatePage(scope.UserID, scope.SessionID, q.Query, page)
	if err != nil {
		return ReferenceSearchResult{}, err
	}
	res := ReferenceSearchResult{Lane: "solo", Source: string(referenceSearchSourceSearch)}
	if len(rows) > soloapi.ReferencePageSize {
		rows = rows[:soloapi.ReferencePageSize]
		res.NextPage = page + 1
	}
	items := make([]SoloReferenceItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, SoloReferenceItem{Kind: models.ReferenceKindSolo, Target: r.ID, Title: r.Title, Status: r.Status, LastActiveAt: r.LastActiveAt})
	}
	res.Items = items
	return res, nil
}
