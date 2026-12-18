package session

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

// ReferenceScope stands in for a Solo session outside Solo: the sender, the
// Agent, and the repositories that GitHub search covers with their own
// credentials. Workflow launches and run chats build one per request.
func ReferenceScope(user, agentName string, repos []models.SessionRepo) refapi.Scope {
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
func (s *SoloService) SearchScopedReferences(ctx context.Context, scope refapi.Scope, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	return s.references().Search(ctx, scope, q)
}
