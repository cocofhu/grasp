package services

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/conversationwire"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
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
func (s *SoloService) SearchReferences(ctx context.Context, id, user string, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return ReferenceSearchResult{}, err
	}
	return s.SearchScopedReferences(ctx, newSoloReferenceScope(row.ID, row.UserID, row.AgentName, row.Repos), q)
}

// SearchLaunchReferences lists candidates before a session exists: GitHub
// searches the repositories picked for the launch, with the chosen agent's
// credential.
func (s *SoloService) SearchLaunchReferences(ctx context.Context, user, agentName string, projectIDs []string, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	choices := make([]SoloRepoChoice, 0, len(projectIDs))
	for _, id := range projectIDs {
		if id = strings.TrimSpace(id); id != "" {
			choices = append(choices, SoloRepoChoice{ProjectID: id})
		}
	}
	repos, err := s.projects.Snapshot(choices)
	if err != nil {
		return ReferenceSearchResult{}, err
	}
	return s.SearchScopedReferences(ctx, refapi.Scope{UserID: user, AgentName: strings.TrimSpace(agentName), Repos: repos}, q)
}

func (s *SoloService) searchGitHubReferences(ctx context.Context, scope refapi.Scope, q ReferenceSearchQuery, discussion bool) ReferenceSearchResult {
	tokens := map[githubRepo]string{}
	tokenOf := func(r githubRepo) string {
		if t, ok := tokens[r]; ok {
			return t
		}
		t := s.githubToken(scope.Repos, r.Owner, r.Repo)
		tokens[r] = t
		return t
	}
	req := hostingapi.GitHubSearchRequest{
		Query: q.Query, Kinds: q.Kinds, State: q.State, Page: q.Page, Repos: hostingapi.GitHubRepositories(scope.Repos),
	}
	client := s.githubClient()
	search := client.Search
	if discussion {
		search = client.SearchDiscussions
	}
	found, err := search(ctx, req, tokenOf)
	if err != nil {
		failure := &ReferenceSearchError{Code: apperr.GitHubFailed, Message: err.Error(), Reason: githubErrUpstream}
		if ge, ok := err.(*hostingapi.GitHubError); ok {
			failure.Code, failure.Params, failure.Reason, failure.RetryAfterMs = ge.TextCode, ge.Params, ge.Code, ge.RetryAfter.Milliseconds()
		}
		return ReferenceSearchResult{Lane: string(q.Lane), Items: []githubItem{}, Error: failure}
	}
	return ReferenceSearchResult{Lane: string(q.Lane), Items: found.Items, Total: found.Total, NextPage: found.NextPage, Incomplete: found.Incomplete,
		Source: found.Source, Hint: found.Hint, RateLimit: found.RateLimit, Counts: found.Counts}
}
