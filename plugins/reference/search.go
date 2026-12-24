package reference

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

// SearchReferences lists @ candidates for session id. Sessions are the
// user's own, matched by title only; GitHub stays on the session's repos
// except for exact targets.
func (m *module) SearchReferences(ctx context.Context, id, user string, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	scope, err := m.scopes.SessionReferenceScope(id, user)
	if err != nil {
		return chatref.SearchResult{}, err
	}
	return m.Search(ctx, scope, q)
}

// SearchLaunchReferences lists candidates before a session exists: GitHub
// searches the repositories picked for the launch, with the chosen agent's
// credential.
func (m *module) SearchLaunchReferences(ctx context.Context, user, agentName string, repositoryIDs []string, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	scope, err := m.scopes.LaunchReferenceScope(user, agentName, repositoryIDs)
	if err != nil {
		return chatref.SearchResult{}, err
	}
	return m.Search(ctx, scope, q)
}
