package github

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"

	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	codehostingcodes "github.com/cocofhu/grasp/plugins/code-hosting/api/errcodes"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
)

const discussionFields = `number title closed updatedAt comments { totalCount }`

const discussionLookupQuery = `query($owner: String!, $repo: String!, $number: Int!) {
  repository(owner: $owner, name: $repo) {
    discussion(number: $number) { ` + discussionFields + ` }
  }
}`

const discussionSearchQuery = `query($query: String!, $first: Int!) {
  search(query: $query, type: DISCUSSION, first: $first) {
    discussionCount
    nodes { ... on Discussion { ` + discussionFields + ` repository { nameWithOwner } } }
  }
}`

type githubDiscussion struct {
	Number     int
	Title      string
	Closed     bool
	UpdatedAt  string
	Comments   struct{ TotalCount int }
	Repository struct{ NameWithOwner string }
}

// errDiscussionNotFound covers a missing Discussion and an invisible repository.
var errDiscussionNotFound = &githubError{Code: githubErrNotFound, TextCode: codehostingcodes.GitHubDiscussionNotFound, Msg: "GitHub Discussion not found or repository not visible"}

func (d githubDiscussion) item(target githubTarget) githubItem {
	state := gitref.ReferenceStateOpen
	if d.Closed {
		state = gitref.ReferenceStateClosed
	}
	return githubItem{Kind: gitref.ReferenceKindGitHubDiscussion, Target: target.String(), Title: d.Title, State: state,
		URL: target.URL(gitref.ReferenceKindGitHubDiscussion), Comments: d.Comments.TotalCount, UpdatedAt: d.UpdatedAt,
		Repo: target.Owner + "/" + target.Repo, Number: target.Number}
}

type discussionResponse struct {
	Data   any
	Errors []struct{ Type string }
}

func (c *githubRefClient) discussionGraphQL(ctx context.Context, token, query string, variables map[string]any, data any) error {
	payload, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return err
	}
	response := discussionResponse{Data: data}
	if err := c.request(ctx, http.MethodPost, "/graphql", token, payload, &response); err != nil {
		return err
	}
	if len(response.Errors) == 0 {
		return nil
	}
	switch response.Errors[0].Type {
	case "NOT_FOUND":
		return errDiscussionNotFound
	case "FORBIDDEN":
		return &githubError{Code: githubErrForbidden, TextCode: codehostingcodes.GitHubDiscussionForbidden, Msg: "GitHub credential cannot read Discussions"}
	case "RATE_LIMITED":
		if r, ok := c.rateLimit(token, "graphql"); ok {
			return githubRateLimited(r.ResetAt.Sub(c.now()))
		}
	}
	return &githubError{Code: githubErrUpstream, TextCode: codehostingcodes.GitHubDiscussionFailed, Msg: "GitHub Discussion request failed"}
}

func (c *githubRefClient) ExactDiscussion(ctx context.Context, target githubTarget, token string) (githubItem, error) {
	var data struct {
		Repository struct{ Discussion *githubDiscussion }
	}
	if err := c.discussionGraphQL(ctx, token, discussionLookupQuery,
		map[string]any{"owner": target.Owner, "repo": target.Repo, "number": target.Number}, &data); err != nil {
		return githubItem{}, err
	}
	if data.Repository.Discussion == nil {
		return githubItem{}, errDiscussionNotFound
	}
	return data.Repository.Discussion.item(target), nil
}

func (c *githubRefClient) SearchDiscussions(ctx context.Context, req githubSearchRequest, tokenOf hostingapi.GitHubTokenResolver) (githubSearchResult, error) {
	res := githubSearchResult{Items: []githubItem{}, Source: string(referenceSearchSourceNone)}
	var defaultRepo *githubRepo
	if len(req.Repos) == 1 {
		defaultRepo = &req.Repos[0]
	}
	segment := hostingapi.GitHubURLSegment(req.Query)
	if segment == githubURLPartIssues || segment == githubURLPartPull {
		return res, nil
	}
	if target, ok := hostingapi.ParseGitHubTarget(req.Query, defaultRepo); ok {
		token := tokenOf(githubRepo{Owner: target.Owner, Repo: target.Repo})
		if token == "" {
			res.Hint = referenceHintDiscussionCredential
			return res, nil
		}
		item, err := c.ExactDiscussion(ctx, target, token)
		if hostingapi.GitHubErrorCode(err) == githubErrNotFound && segment == "" {
			return res, nil // A bare #number may be an Issue or PR.
		}
		if err != nil {
			return res, err
		}
		total := 1
		return githubSearchResult{Items: []githubItem{item}, Total: &total, Source: string(referenceSearchSourceExact)}, nil
	}
	if len(req.Repos) == 0 {
		res.Hint = referenceHintDiscussionNoRepo
		return res, nil
	}
	page := max(req.Page, 1)
	if page > githubMaxDepth/githubPageSize {
		return res, githubPageLimit()
	}
	groups := map[string][]githubRepo{}
	for _, repo := range req.Repos {
		if token := tokenOf(repo); token != "" {
			groups[token] = append(groups[token], repo)
		}
	}
	if len(groups) == 0 {
		res.Hint = referenceHintDiscussionCredential
		return res, nil
	}

	// Fetch the ordered prefix for each credential. Merging those prefixes
	// supplies one page across repos without sharing a credential across scopes.
	type batch struct {
		items []githubItem
		total int
		err   error
	}
	var loading sync.WaitGroup
	batches := make(chan batch, len(groups))
	for token, repositories := range groups {
		loading.Go(func() {
			items, total, err := c.discussionSearchBatch(ctx, token, repositories, req, page*githubPageSize)
			batches <- batch{items, total, err}
		})
	}
	loading.Wait()
	close(batches)
	var lastErr error
	var total, successful int
	for found := range batches {
		if found.err != nil {
			lastErr = found.err
			continue
		}
		successful++
		total += found.total
		res.Items = append(res.Items, found.items...)
	}
	if successful == 0 {
		return res, lastErr
	}
	sort.Slice(res.Items, func(i, j int) bool {
		if res.Items[i].UpdatedAt != res.Items[j].UpdatedAt {
			return res.Items[i].UpdatedAt > res.Items[j].UpdatedAt
		}
		return res.Items[i].Target < res.Items[j].Target
	})
	start := min((page-1)*githubPageSize, len(res.Items))
	res.Items = res.Items[start:min(page*githubPageSize, len(res.Items))]
	res.Source, res.Total = string(referenceSearchSourceSearch), &total
	res.Incomplete = lastErr != nil
	if page*githubPageSize < min(total, githubMaxDepth) {
		res.NextPage = page + 1
	}
	return res, nil
}

func (c *githubRefClient) discussionSearchBatch(ctx context.Context, token string, repos []githubRepo, req githubSearchRequest, limit int) ([]githubItem, int, error) {
	parts := []string{"sort:updated-desc"}
	allowed := make(map[string]githubRepo, len(repos))
	for _, repo := range repos {
		name := repo.Owner + "/" + repo.Repo
		allowed[strings.ToLower(name)] = repo
		parts = append(parts, "repo:"+name)
	}
	if req.State != githubAnyIssueStateAll {
		parts = append(parts, "is:open")
	}
	// Quote the keywords as a phrase so typed text cannot add search qualifiers.
	if term := strings.TrimSpace(strings.NewReplacer(`"`, " ", `\`, " ").Replace(req.Query)); term != "" {
		parts = append(parts, `"`+term+`"`)
	}
	var data struct {
		Search struct {
			DiscussionCount int
			Nodes           []githubDiscussion
		}
	}
	if err := c.discussionGraphQL(ctx, token, discussionSearchQuery, map[string]any{"query": strings.Join(parts, " "), "first": limit}, &data); err != nil {
		return nil, 0, err
	}
	items := make([]githubItem, 0, len(data.Search.Nodes))
	for _, d := range data.Search.Nodes {
		repo, ok := allowed[strings.ToLower(d.Repository.NameWithOwner)]
		if !ok || d.Number < 1 || (req.State != githubAnyIssueStateAll && d.Closed) {
			continue
		}
		items = append(items, d.item(githubTarget{Owner: repo.Owner, Repo: repo.Repo, Number: d.Number}))
	}
	return items, data.Search.DiscussionCount, nil
}
