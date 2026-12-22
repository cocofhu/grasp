package references

import (
	"context"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

func referenceScopeOf(row *conversationapi.Session) refapi.Scope {
	if row == nil {
		return refapi.Scope{}
	}
	return newConversationReferenceScope(row.ID, row.UserID, row.AgentName, row.Repos)
}

// Prepare validates explicit picks at send time. Conversation targets must
// be other sessions of the same user; GitHub targets get one access check with
// the credential the sandbox would use. The snapshot is pinned later, when the
// turn begins.
func (s *Service) Prepare(ctx context.Context, row *conversationapi.Session, inputs []refapi.ReferenceInput) ([]models.MessageReference, error) {
	return s.PrepareScoped(ctx, referenceScopeOf(row), inputs)
}

// Pin anchors Conversation history when the turn begins, and preserves the
// artifact revision recorded at send time. A target deleted while queued is
// marked and the turn still runs.
func (s *Service) Pin(row *conversationapi.Session, refs []models.MessageReference) []models.MessageReference {
	return s.sources.Pin(context.Background(), referenceScopeOf(row), refs)
}

// PrepareScoped validates picks for an already authorized scope.
func (s *Service) PrepareScoped(ctx context.Context, scope refapi.Scope, inputs []refapi.ReferenceInput) ([]models.MessageReference, error) {
	return s.sources.Prepare(ctx, scope, inputs)
}
