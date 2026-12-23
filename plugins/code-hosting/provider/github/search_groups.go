package github

import (
	"context"
	"sort"
	"sync"

	"github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
)

// Resolve serially: the caller may cache credentials in a request-local map.
// Each group fetches an ordered prefix so a page can straddle repositories
// without skipping earlier results from another group.
func (c *githubRefClient) searchRepositoryGroups(ctx context.Context, req githubSearchRequest, query string, page int, want map[gitref.ReferenceKind]bool, tokenOf api.GitHubTokenResolver) (githubSearchResult, error) {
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

func mergeRepositoryPages(batches []repositoryBatch, page int) (githubSearchResult, error) {
	res := githubSearchResult{Items: []githubItem{}, Source: string(referenceSearchSourceSearch)}
	var firstErr error
	var total, issues, prs int
	var successful, counted, issueCounts, prCounts int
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
		if found.Total != nil {
			counted++
			total += *found.Total
		}
		if found.Counts != nil {
			if found.Counts.Issue != nil {
				issueCounts++
				issues += *found.Counts.Issue
			}
			if found.Counts.PR != nil {
				prCounts++
				prs += *found.Counts.PR
			}
		}
		if found.RateLimit != nil && (res.RateLimit == nil || found.RateLimit.Remaining < res.RateLimit.Remaining) {
			res.RateLimit = found.RateLimit
		}
	}
	if successful == 0 {
		return githubSearchResult{}, firstErr
	}
	if counted == len(batches) {
		res.Total = &total
	}
	// Never present a partial count as the total for all repositories.
	if issueCounts == len(batches) || prCounts == len(batches) {
		res.Counts = &githubCounts{}
		if issueCounts == len(batches) {
			res.Counts.Issue = &issues
		}
		if prCounts == len(batches) {
			res.Counts.PR = &prs
		}
	}
	sort.Slice(res.Items, func(i, j int) bool {
		a, b := res.Items[i], res.Items[j]
		if a.UpdatedAt != b.UpdatedAt {
			return a.UpdatedAt > b.UpdatedAt
		}
		return a.Target < b.Target
	})
	end := page * githubPageSize
	if end < githubMaxDepth && (more || end < total || end < len(res.Items)) {
		res.NextPage = page + 1
	}
	res.Items = res.Items[min(end-githubPageSize, len(res.Items)):min(end, len(res.Items))]
	return res, nil
}
