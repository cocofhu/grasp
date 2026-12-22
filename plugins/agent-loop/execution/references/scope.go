package references

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/conversationwire"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// Scope describes a sender, the
// Agent, and the repositories that GitHub search covers with their own
// credentials.
func Scope(user, agentName string, repos []reporef.SessionRepo) conversationwire.ReferenceScope {
	scope := conversationwire.ReferenceScope{UserID: user, AgentName: strings.TrimSpace(agentName)}
	for _, r := range repos {
		if strings.TrimSpace(r.RepoURL) != "" {
			scope.Repos = append(scope.Repos, r)
		}
	}
	return scope
}

// SearchScopedReferences lists @ candidates in the sender's workspace and
// the scope's GitHub repositories.
func (s *Service) SearchScopedReferences(ctx context.Context, scope conversationwire.ReferenceScope, q conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error) {
	return s.sources.Search(ctx, scope, q)
}
