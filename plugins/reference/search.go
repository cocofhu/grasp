package reference

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/reference/api"
)

// SearchReferences uses the saved chat's project and repository scope.
func (m *module) SearchReferences(ctx context.Context, id, user string, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	scope, err := m.scopes.SessionReferenceScope(id, user)
	if err != nil {
		return chatref.SearchResult{}, err
	}
	return m.search(scope.WithinProject(ctx), scope, q)
}

// SearchLaunchReferences lists candidates before a session exists: GitHub
// searches the repositories picked for the launch, with the chosen agent's
// credential.
func (m *module) SearchLaunchReferences(ctx context.Context, user, agentName string, repositoryIDs []string, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	if len(q.Targets) > maxReferences {
		return chatref.SearchResult{}, api.TooManyReferences(maxReferences)
	}
	if projectID := strings.TrimSpace(q.ProjectID); q.Lane == chatref.SearchLaneConversation && projectID != "" {
		scope, err := m.scopes.LaunchConversationScope(ctx, user, projectID)
		if err != nil {
			return chatref.SearchResult{}, err
		}
		return m.search(scope.WithinProject(ctx), scope, q)
	}
	scope, err := m.launchScope(user, agentName, repositoryIDs)
	if err != nil {
		return chatref.SearchResult{}, err
	}
	return m.search(ctx, scope, q)
}

// launchScope stands in for the session a launch will create: the
// picked repositories and the chosen agent.
func (m *module) launchScope(user, agentName string, repositoryIDs []string) (chatref.ReferenceScope, error) {
	choices := make([]reporef.RepoChoice, 0, len(repositoryIDs))
	for _, id := range repositoryIDs {
		if id = strings.TrimSpace(id); id != "" {
			choices = append(choices, reporef.RepoChoice{RepositoryID: id})
		}
	}
	repos, err := m.repositories.Snapshot(choices)
	if err != nil {
		return chatref.ReferenceScope{}, err
	}
	return chatref.ReferenceScope{UserID: user, AgentName: strings.TrimSpace(agentName), Repos: repos}, nil
}
