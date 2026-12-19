package session

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/conversationwire"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
)

// ReferenceSearchQuery is one picker lane request. Kinds narrows the GitHub
// issue and PR lane. Discussions and artifacts have independent lanes.
type ReferenceSearchQuery = refapi.SearchQuery

// ReferenceSearchError is a lane's failure, shown inside that lane only:
// code, message and params read like an API error, and reason is the GitHub
// failure the picker branches on.
type ReferenceSearchError = conversationwire.SearchError

// ReferenceSearchResult holds exactly one lane.
type ReferenceSearchResult = conversationwire.SearchResult

// SearchReferences lists @ candidates for session id. Sessions are the
// user's own, matched by title only; GitHub stays on the session's repos
// except for exact targets.
func (s *ConversationService) SearchReferences(ctx context.Context, id, user string, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	scope, err := s.SessionReferenceScope(id, user)
	if err != nil {
		return ReferenceSearchResult{}, err
	}
	return s.SearchScopedReferences(ctx, scope, q)
}

// SessionReferenceScope is the reference scope of session id for its owner.
func (s *ConversationService) SessionReferenceScope(id, user string) (refapi.Scope, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return refapi.Scope{}, err
	}
	return newConversationReferenceScope(row.ID, row.UserID, row.AgentName, row.Repos), nil
}

// SearchLaunchReferences lists candidates before a session exists: GitHub
// searches the repositories picked for the launch, with the chosen agent's
// credential.
func (s *ConversationService) SearchLaunchReferences(ctx context.Context, user, agentName string, repositoryIDs []string, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	scope, err := s.LaunchReferenceScope(user, agentName, repositoryIDs)
	if err != nil {
		return ReferenceSearchResult{}, err
	}
	return s.SearchScopedReferences(ctx, scope, q)
}

// LaunchReferenceScope stands in for the session a launch will create: the
// picked repositories and the chosen agent.
func (s *ConversationService) LaunchReferenceScope(user, agentName string, repositoryIDs []string) (refapi.Scope, error) {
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
