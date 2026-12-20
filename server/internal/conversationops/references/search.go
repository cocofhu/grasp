package references

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/conversationwire"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
)

// SearchReferences lists @ candidates for session id. Sessions are the
// user's own, matched by title only; GitHub stays on the session's repos
// except for exact targets.
func (s *Service) SearchReferences(ctx context.Context, id, user string, q refapi.SearchQuery) (conversationwire.SearchResult, error) {
	scope, err := s.SessionReferenceScope(id, user)
	if err != nil {
		return conversationwire.SearchResult{}, err
	}
	return s.SearchScopedReferences(ctx, scope, q)
}

// SessionReferenceScope is the reference scope of session id for its owner.
func (s *Service) SessionReferenceScope(id, user string) (refapi.Scope, error) {
	row, err := s.records.Require(id, user)
	if err != nil {
		return refapi.Scope{}, err
	}
	return newConversationReferenceScope(row.ID, row.UserID, row.AgentName, row.Repos), nil
}

// SearchLaunchReferences lists candidates before a session exists: GitHub
// searches the repositories picked for the launch, with the chosen agent's
// credential.
func (s *Service) SearchLaunchReferences(ctx context.Context, user, agentName string, repositoryIDs []string, q refapi.SearchQuery) (conversationwire.SearchResult, error) {
	scope, err := s.LaunchReferenceScope(user, agentName, repositoryIDs)
	if err != nil {
		return conversationwire.SearchResult{}, err
	}
	return s.SearchScopedReferences(ctx, scope, q)
}

// LaunchReferenceScope stands in for the session a launch will create: the
// picked repositories and the chosen agent.
func (s *Service) LaunchReferenceScope(user, agentName string, repositoryIDs []string) (refapi.Scope, error) {
	choices := make([]reporef.RepoChoice, 0, len(repositoryIDs))
	for _, id := range repositoryIDs {
		if id = strings.TrimSpace(id); id != "" {
			choices = append(choices, reporef.RepoChoice{RepositoryID: id})
		}
	}
	repos, err := s.repositories.Snapshot(choices)
	if err != nil {
		return refapi.Scope{}, err
	}
	return refapi.Scope{UserID: user, AgentName: strings.TrimSpace(agentName), Repos: repos}, nil
}
