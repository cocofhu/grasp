package session

import (
	"context"

	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

func referenceScopeOf(row *conversationapi.Session) refapi.Scope {
	if row == nil {
		return refapi.Scope{}
	}
	return newConversationReferenceScope(row.ID, row.UserID, row.AgentName, row.Repos)
}

// prepareReferences validates explicit picks at send time. Conversation targets must
// be other sessions of the same user; GitHub targets get one access check with
// the credential the sandbox would use. The snapshot is pinned later, when the
// turn begins.
func (s *ConversationService) prepareReferences(ctx context.Context, row *conversationapi.Session, inputs []ReferenceInput) ([]models.MessageReference, error) {
	return s.references().Prepare(ctx, referenceScopeOf(row), inputs)
}

// pinReferences anchors Conversation history when the turn begins, and preserves the
// artifact revision recorded at send time. A target deleted while queued is
// marked and the turn still runs.
func (s *ConversationService) pinReferences(row *conversationapi.Session, refs []models.MessageReference) []models.MessageReference {
	return s.references().Pin(context.Background(), referenceScopeOf(row), refs)
}
