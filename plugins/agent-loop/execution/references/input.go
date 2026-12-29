package references

import (
	"context"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

func referenceScopeOf(row *conversationapi.Session) chatref.ReferenceScope {
	if row == nil {
		return chatref.ReferenceScope{}
	}
	scope := newConversationReferenceScope(row.ID, row.UserID, row.AgentName, row.Repos)
	if message.IsProjectChat(row.ID) {
		scope.SharedProjectID = row.ProjectID
	}
	return scope
}

// Prepare validates explicit picks at send time. Conversation targets must
// be other sessions of the same user; GitHub targets get one access check with
// the credential the sandbox would use. The snapshot is pinned later, when the
// turn begins.
func (s *Service) Prepare(ctx context.Context, row *conversationapi.Session, inputs []chatref.ReferenceInput) ([]chatref.Reference, error) {
	return s.PrepareScoped(ctx, referenceScopeOf(row), inputs)
}

// Pin anchors Conversation history when the turn begins, and preserves the
// artifact revision recorded at send time. A target deleted while queued is
// marked and the turn still runs.
func (s *Service) Pin(row *conversationapi.Session, refs []chatref.Reference) []chatref.Reference {
	scope := referenceScopeOf(row)
	return s.sources.Pin(scope.WithinProject(context.Background()), scope, refs)
}

// PrepareScoped validates picks for an already authorized scope.
func (s *Service) PrepareScoped(ctx context.Context, scope chatref.ReferenceScope, inputs []chatref.ReferenceInput) ([]chatref.Reference, error) {
	return s.sources.Prepare(scope.WithinProject(ctx), scope, inputs)
}
