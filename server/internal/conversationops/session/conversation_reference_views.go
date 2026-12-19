package session

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

func newConversationReferenceScope(sessionID, userID, agent string, repos []conversationwire.Repository) refapi.Scope {
	return refapi.Scope{SessionID: sessionID, UserID: userID, AgentName: agent, Repos: repos}
}

// renderReferenceIndex lists references from earlier turns for an Agent that starts over.
func (s *ConversationService) renderReferenceIndex(l lang.Tag, references []models.MessageReference) string {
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
