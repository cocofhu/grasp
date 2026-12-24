package github

import (
	"context"
	"sort"
	"sync"

	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
)

// Resolve serially: the caller may cache credentials in a request-local map.
// Each group fetches an ordered prefix so a page can straddle repositories
// without skipping earlier results from another group.
func (c *githubRefClient) searchRepositoryGroups(ctx context.Context, req githubSearchRequest, query string, page int, want map[gitref.ReferenceKind]bool, tokenOf hostingapi.GitHubTokenResolver) (githubSearchResult, error) {
	groups := make(map[string][]githubRepo)
	var tokens []string
	for _, repo := range req.Repos {
		token := tokenOf(repo)
		if _, ok := groups[token]; !ok {
			tokens = append(tokens, token)
		}
		groups[token] = append(groups[token], repo)
	}
	if len(tokens) == 1 {
		return c.searchRepositoryPage(ctx, req, query, page, want, tokens[0], false)
	}
	results := make([]repositoryBatch, len(tokens))
	var workers sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, token := range tokens {
		slots <- struct{}{}
		workers.Go(func() {
			defer func() { <-slots }()
			batch := req
			batch.Repos = groups[token]
			results[i].page, results[i].err = c.searchRepositoryPage(ctx, batch, query, page, want, token, true)
		})
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return githubSearchResult{}, err
	}
	return mergeRepositoryPages(results, page)
}

type repositoryBatch struct {
	page githubSearchResult
	err  error
}

// Counts are optional per repository group. A partial sum is useful for
// pagination, but only a complete sum can be displayed as a total.
type searchCount struct {
	sum, groups int
}

func (c *searchCount) add(value *int) {
	if value != nil {
		c.sum += *value
		c.groups++
	}
}

func (c searchCount) complete(groups int) *int {
	if c.groups != groups {
		return nil
	}
	return &c.sum
}

func mergeRepositoryPages(batches []repositoryBatch, page int) (githubSearchResult, error) {
	res := githubSearchResult{Items: []githubItem{}, Source: string(referenceSearchSourceSearch)}
	var firstErr error
	var total, issues, prs searchCount
	var successful int
	more := false
	for _, batch := range batches {
		if batch.err != nil {
			if firstErr == nil {
				firstErr = batch.err
			}
			res.Incomplete = true
			continue
		}
		successful++
		found := batch.page
		if found.Hint != gitref.NoHint {
			return found, nil
		}
		if gitref.ReferenceSearchSource(found.Source) == referenceSearchSourceRecent {
			res.Source = found.Source
		}
		res.Incomplete = res.Incomplete || found.Incomplete
		res.Items = append(res.Items, found.Items...)
		more = more || found.NextPage != 0
		total.add(found.Total)
		if found.Counts != nil {
			issues.add(found.Counts.Issue)
			prs.add(found.Counts.PR)
		}
		if found.RateLimit != nil && (res.RateLimit == nil || found.RateLimit.Remaining < res.RateLimit.Remaining) {
			res.RateLimit = found.RateLimit
		}
	}
	if successful == 0 {
		return githubSearchResult{}, firstErr
	}
	res.Total = total.complete(len(batches))
	counts := githubCounts{Issue: issues.complete(len(batches)), PR: prs.complete(len(batches))}
	if counts.Issue != nil || counts.PR != nil {
		res.Counts = &counts
	}
	// A larger prefix on the next page must not move a new tie ahead of
	// earlier items. Batches already follow group and upstream order.
	sort.SliceStable(res.Items, func(i, j int) bool {
		return res.Items[i].UpdatedAt > res.Items[j].UpdatedAt
	})
	end := page * githubPageSize
	if end < githubMaxDepth && (more || end < total.sum || end < len(res.Items)) {
		res.NextPage = page + 1
	}
	res.Items = res.Items[min(end-githubPageSize, len(res.Items)):min(end, len(res.Items))]
	return res, nil
}
