package session

import (
	"context"
	"strings"

	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
)

// ReferenceScope stands in for a Conversation outside Conversation: the sender, the
// Agent, and the repositories that GitHub search covers with their own
// credentials.
func ReferenceScope(user, agentName string, repos []reporef.SessionRepo) refapi.Scope {
	scope := refapi.Scope{UserID: user, AgentName: strings.TrimSpace(agentName)}
	for _, r := range repos {
		if strings.TrimSpace(r.RepoURL) != "" {
			scope.Repos = append(scope.Repos, r)
		}
	}
	return scope
}

// SearchScopedReferences lists @ candidates in the sender's workspace and
// the scope's GitHub repositories.
func (s *ConversationService) SearchScopedReferences(ctx context.Context, scope refapi.Scope, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	return s.references().Search(ctx, scope, q)
}
