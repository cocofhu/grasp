package github

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
)

const (
	githubURLPartIssues       = "issues"
	githubURLPartPull         = "pull"
	githubURLPartRepos        = "repos"
	githubSearchQualifierRepo = "repo"
	githubSearchQualifierOrg  = "org"
	githubSearchQualifierUser = "user"
	githubAnyIssueStateAll    = "all"
)

const (
	githubCacheTTL       = 60 * time.Second
	githubCacheSize      = 500
	githubRequestTimeout = 3 * time.Second
	githubPageSize       = 20
	githubMaxDepth       = 100
	// githubSearchReserve keeps search calls back so exact lookups still work
	// before GitHub starts rejecting every request.
	githubSearchReserve = 5
)

const (
	githubURLPartDiscussions          = hostingapi.GitHubDiscussionPath
	githubErrNotFound                 = gitref.GitHubNotFound
	githubErrUnauthorized             = gitref.GitHubUnauthorized
	githubErrForbidden                = gitref.GitHubForbidden
	githubErrRateLimited              = gitref.GitHubRateLimited
	githubErrTimeout                  = gitref.GitHubTimeout
	githubErrUpstream                 = gitref.GitHubUpstream
	githubErrInvalid                  = gitref.GitHubInvalid
	referenceHintNoRepo               = gitref.NoRepository
	referenceHintQueryTooShort        = gitref.QueryTooShort
	referenceHintDiscussionCredential = gitref.DiscussionCredential
	referenceHintDiscussionNoRepo     = gitref.DiscussionNoRepo
	referenceSearchSourceSearch       = gitref.ReferenceSearchSourceSearch
	referenceSearchSourceNone         = gitref.ReferenceSearchSourceNone
	referenceSearchSourceExact        = gitref.ReferenceSearchSourceExact
	referenceSearchSourceRecent       = gitref.ReferenceSearchSourceRecent
)

type githubRefError = gitref.GitHubError
type githubError = hostingapi.GitHubError
type githubRepo = hostingapi.GitHubRepository
type githubTarget = hostingapi.GitHubTarget
type githubItem = hostingapi.GitHubItem
type githubSearchRequest = hostingapi.GitHubSearchRequest
type githubSearchResult = hostingapi.GitHubSearchResult
type githubCounts = gitref.GitHubCounts

// githubPageLimit refuses a search page past the depth GitHub serves.
func githubPageLimit() *githubError {
	return &githubError{Code: githubErrInvalid, TextCode: referencecodes.GitHubPageLimit, Params: map[string]any{"max": githubMaxDepth},
		Msg: fmt.Sprintf("results stop at item %d", githubMaxDepth)}
}

type githubIssue struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	State       string `json:"state"`
	HTMLURL     string `json:"html_url"`
	Comments    int    `json:"comments"`
	UpdatedAt   string `json:"updated_at"`
	RepoURL     string `json:"repository_url"`
	PullRequest *struct {
		MergedAt *string `json:"merged_at"`
	} `json:"pull_request"`
}

func (it githubIssue) item(t githubTarget) githubItem {
	kind, state := gitref.ReferenceKindGitHubIssue, gitref.ReferenceState(it.State)
	if it.PullRequest != nil {
		kind = gitref.ReferenceKindGitHubPR
		if it.PullRequest.MergedAt != nil && *it.PullRequest.MergedAt != "" {
			state = gitref.ReferenceStateMerged
		}
	}
	return githubItem{Kind: kind, Target: t.String(), Title: it.Title, State: state, URL: it.HTMLURL, Comments: it.Comments,
		UpdatedAt: it.UpdatedAt, Repo: t.Owner + "/" + t.Repo, Number: t.Number}
}

type githubRateLimit = gitref.GitHubRateLimit

type githubCacheEntry struct {
	key  string
	body []byte
	etag string
	at   time.Time
}

// githubRefClient is the only place that talks to the GitHub API for
// references. Tokens arrive per call and are kept only as hashed cache keys.
type githubRefClient struct {
	http    *http.Client
	apiBase string
	now     func() time.Time

	mu    sync.Mutex
	order *list.List
	cache map[string]*list.Element
	rate  map[string]githubRateLimit
}

func NewReferenceClient(apiBase string, client *http.Client) *githubRefClient {
	if client == nil {
		client = &http.Client{}
	}
	return &githubRefClient{http: client, apiBase: strings.TrimRight(apiBase, "/"), now: time.Now,
		order: list.New(), cache: map[string]*list.Element{}, rate: map[string]githubRateLimit{}}
}

func githubTokenKey(token string) string {
	if token == "" {
		return "anon"
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:8])
}

func (c *githubRefClient) cached(key string) (githubCacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.cache[key]
	if !ok {
		return githubCacheEntry{}, false
	}
	c.order.MoveToFront(el)
	return *el.Value.(*githubCacheEntry), true
}

func (c *githubRefClient) store(entry githubCacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.cache[entry.key]; ok {
		el.Value = &entry
		c.order.MoveToFront(el)
		return
	}
	c.cache[entry.key] = c.order.PushFront(&entry)
	for c.order.Len() > githubCacheSize {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.cache, last.Value.(*githubCacheEntry).key)
	}
}

func (c *githubRefClient) rateLimit(token, resource string) (githubRateLimit, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.rate[githubTokenKey(token)+":"+resource]
	return r, ok
}

func (c *githubRefClient) track(token string, h http.Header) {
	remaining := h.Get("X-Ratelimit-Remaining")
	if remaining == "" {
		return
	}
	n, err := strconv.Atoi(remaining)
	if err != nil {
		return
	}
	resource := h.Get("X-Ratelimit-Resource")
	if resource == "" {
		resource = "core"
	}
	reset, _ := strconv.ParseInt(h.Get("X-Ratelimit-Reset"), 10, 64)
	c.mu.Lock()
	c.rate[githubTokenKey(token)+":"+resource] = githubRateLimit{Remaining: n, ResetAt: time.Unix(reset, 0)}
	c.mu.Unlock()
}

func githubRateLimited(wait time.Duration) *githubError {
	seconds := int((wait + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return &githubError{Code: githubErrRateLimited, TextCode: referencecodes.GitHubRateLimited, Params: map[string]any{"seconds": seconds},
		Msg: fmt.Sprintf("GitHub search is rate limited for %ds", seconds), RetryAfter: time.Duration(seconds) * time.Second}
}

// get fetches path with a fresh cache window, then revalidates with ETag so
// a 304 costs no rate limit.
func (c *githubRefClient) get(ctx context.Context, path, token string, out any) error {
	return c.request(ctx, http.MethodGet, path, token, nil, out)
}

func (c *githubRefClient) request(ctx context.Context, method, path, token string, payload []byte, out any) error {
	key := githubTokenKey(token) + " " + method + " " + path + " " + string(payload)
	hit, ok := c.cached(key)
	if ok && c.now().Sub(hit.at) < githubCacheTTL {
		return json.Unmarshal(hit.body, out)
	}
	ctx, cancel := context.WithTimeout(ctx, githubRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.apiBase+path, bytes.NewReader(payload))
	if err != nil {
		return &githubError{Code: githubErrUpstream, TextCode: referencecodes.GitHubRequestInvalid, Msg: "GitHub request is invalid"}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "grasp-references")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if method == http.MethodGet && ok && hit.etag != "" {
		req.Header.Set("If-None-Match", hit.etag)
	}
	res, err := c.http.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return &githubError{Code: githubErrTimeout, TextCode: referencecodes.GitHubTimeout, Params: map[string]any{"timeout": githubRequestTimeout.String()},
				Msg: fmt.Sprintf("GitHub request timed out (%s)", githubRequestTimeout)}
		}
		return &githubError{Code: githubErrUpstream, TextCode: referencecodes.GitHubFailed, Msg: "GitHub request failed"}
	}
	defer func() { _ = res.Body.Close() }()
	c.track(token, res.Header)
	switch {
	case res.StatusCode == http.StatusNotModified && ok:
		hit.at = c.now()
		c.store(hit)
		return json.Unmarshal(hit.body, out)
	case res.StatusCode == http.StatusNotFound:
		return &githubError{Code: githubErrNotFound, TextCode: referencecodes.GitHubNotFound, Msg: "GitHub 404: repository not visible or number not found"}
	case res.StatusCode == http.StatusUnauthorized:
		return &githubError{Code: githubErrUnauthorized, TextCode: referencecodes.GitHubUnauthorized, Msg: "GitHub credential is invalid or expired"}
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests:
		if retry, _ := strconv.Atoi(res.Header.Get("Retry-After")); retry > 0 {
			return githubRateLimited(time.Duration(retry) * time.Second)
		}
		if res.Header.Get("X-Ratelimit-Remaining") == "0" {
			reset, _ := strconv.ParseInt(res.Header.Get("X-Ratelimit-Reset"), 10, 64)
			return githubRateLimited(time.Unix(reset, 0).Sub(c.now()))
		}
		return &githubError{Code: githubErrForbidden, TextCode: referencecodes.GitHubForbidden, Msg: "GitHub denied access to the repository"}
	case res.StatusCode < 200 || res.StatusCode > 299:
		return &githubError{Code: githubErrUpstream, TextCode: referencecodes.GitHubStatus, Params: map[string]any{"status": res.StatusCode},
			Msg: fmt.Sprintf("GitHub returned %d", res.StatusCode)}
	}
	var body json.RawMessage
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&body); err != nil {
		return &githubError{Code: githubErrUpstream, TextCode: referencecodes.GitHubResponseInvalid, Msg: "GitHub response could not be parsed"}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return err
	}
	// GraphQL reports failures inside an HTTP 200 envelope. Never replay
	// them from the response cache after the upstream has recovered.
	if result, ok := out.(*discussionResponse); ok && len(result.Errors) > 0 {
		return nil
	}
	c.store(githubCacheEntry{key: key, body: body, etag: res.Header.Get("ETag"), at: c.now()})
	return nil
}

// Exact looks up one issue or pull request. It is not limited to the
// session's repositories: what the credential can read decides.
func (c *githubRefClient) Exact(ctx context.Context, t githubTarget, token string) (githubItem, error) {
	var it githubIssue
	if err := c.get(ctx, fmt.Sprintf("/repos/%s/%s/issues/%d", url.PathEscape(t.Owner), url.PathEscape(t.Repo), t.Number), token, &it); err != nil {
		return githubItem{}, err
	}
	return it.item(t), nil
}

func wantKinds(kinds []string) map[gitref.ReferenceKind]bool {
	want := map[gitref.ReferenceKind]bool{}
	for _, raw := range kinds {
		k := gitref.ReferenceKind(raw)
		if k == gitref.ReferenceKindGitHubIssue || k == gitref.ReferenceKindGitHubPR {
			want[k] = true
		}
	}
	if len(want) == 0 {
		want[gitref.ReferenceKindGitHubIssue], want[gitref.ReferenceKindGitHubPR] = true, true
	}
	return want
}

// Search: an exact target is one GET; an empty query for both kinds lists
// recently updated items without search quota; otherwise one page of the
// search API. Counts come with the first page only.
func (c *githubRefClient) Search(ctx context.Context, req githubSearchRequest, tokenOf hostingapi.GitHubTokenResolver) (githubSearchResult, error) {
	want := wantKinds(req.Kinds)
	if tokenOf == nil {
		tokenOf = func(githubRepo) string { return "" }
	}
	var defaultRepo *githubRepo
	if len(req.Repos) == 1 {
		defaultRepo = &req.Repos[0]
	}
	query := strings.TrimSpace(req.Query)
	if hostingapi.GitHubURLSegment(query) == githubURLPartDiscussions {
		return githubSearchResult{Items: []githubItem{}, Source: string(referenceSearchSourceNone)}, nil
	}
	if t, ok := hostingapi.ParseGitHubTarget(query, defaultRepo); ok {
		item, err := c.Exact(ctx, t, tokenOf(githubRepo{Owner: t.Owner, Repo: t.Repo}))
		if err != nil {
			return githubSearchResult{}, err
		}
		res := githubSearchResult{Items: []githubItem{}, Source: string(referenceSearchSourceExact)}
		if want[item.Kind] {
			res.Items = append(res.Items, item)
		}
		total := len(res.Items)
		res.Total = &total
		return res, nil
	}
	if len(req.Repos) == 0 {
		return githubSearchResult{Items: []githubItem{}, Source: string(referenceSearchSourceNone), Hint: referenceHintNoRepo}, nil
	}
	page := max(req.Page, 1)
	if page > githubMaxDepth/githubPageSize {
		return githubSearchResult{}, githubPageLimit()
	}
	return c.searchRepositoryGroups(ctx, req, query, page, want, tokenOf)
}

func (c *githubRefClient) searchRepositoryPage(ctx context.Context, req githubSearchRequest, query string, page int, want map[gitref.ReferenceKind]bool, token string, grouped bool) (githubSearchResult, error) {
	upstreamPage, size := page, githubPageSize
	if grouped {
		upstreamPage, size = 1, page*githubPageSize
	}
	var kind gitref.ReferenceKind
	if len(want) == 1 {
		kind = gitref.ReferenceKindGitHubIssue
		if want[gitref.ReferenceKindGitHubPR] {
			kind = gitref.ReferenceKindGitHubPR
		}
	}
	var (
		terms      string
		qualifiers []string
		sortParam  string
	)
	if query == "" {
		// The issues endpoint mixes both kinds, so one kind can be missing
		// from every page we may load; a single kind lists through search.
		if kind == gitref.ReferenceKindUnset || c.searchExhausted(token) {
			return c.recentPage(ctx, req, page, want, token, grouped)
		}
		sortParam = "&sort=updated&order=desc"
	} else {
		var err error
		terms, qualifiers, err = splitGitHubQuery(query)
		if err != nil {
			return githubSearchResult{}, err
		}
		if len([]rune(terms)) < 2 && len(qualifiers) == 0 {
			return githubSearchResult{Items: []githubItem{}, Source: string(referenceSearchSourceNone), Hint: referenceHintQueryTooShort}, nil
		}
		if c.searchExhausted(token) {
			r, _ := c.rateLimit(token, "search")
			return githubSearchResult{}, githubRateLimited(r.ResetAt.Sub(c.now()))
		}
	}
	var body struct {
		TotalCount        int           `json:"total_count"`
		IncompleteResults bool          `json:"incomplete_results"`
		Items             []githubIssue `json:"items"`
	}
	if grouped {
		sortParam = "&sort=updated&order=desc"
	}
	q := strings.Join(githubSearchParts(req.Repos, req.State, kind, qualifiers, terms), " ")
	path := fmt.Sprintf("/search/issues?q=%s%s&per_page=%d&page=%d", url.QueryEscape(q), sortParam, size, upstreamPage)
	if err := c.get(ctx, path, token, &body); err != nil {
		return githubSearchResult{}, err
	}
	res := githubSearchResult{
		Items: searchItems(body.Items, want), Total: &body.TotalCount,
		Incomplete: body.IncompleteResults, Source: string(referenceSearchSourceSearch),
	}
	if page*githubPageSize < min(body.TotalCount, githubMaxDepth) {
		res.NextPage = page + 1
	}
	if page == 1 {
		var known map[gitref.ReferenceKind]int
		if kind != gitref.ReferenceKindUnset {
			known = map[gitref.ReferenceKind]int{kind: body.TotalCount}
		}
		res.Counts = c.counts(ctx, req.Repos, req.State, qualifiers, terms, token, known)
	}
	if r, ok := c.rateLimit(token, "search"); ok {
		res.RateLimit = &r
	}
	return res, nil
}

func searchItems(issues []githubIssue, want map[gitref.ReferenceKind]bool) []githubItem {
	items := make([]githubItem, 0, len(issues))
	for _, it := range issues {
		t, ok := targetFromRepositoryURL(it.RepoURL, it.Number)
		if !ok {
			continue
		}
		if item := it.item(t); want[item.Kind] {
			items = append(items, item)
		}
	}
	return items
}

// githubSearchParts builds the search query; kind "" matches both issues and
// pull requests. Listing and counting share it so their numbers agree.
func githubSearchParts(repos []githubRepo, state string, kind gitref.ReferenceKind, qualifiers []string, terms string) []string {
	parts := make([]string, 0, len(repos)+len(qualifiers)+3)
	for _, r := range repos {
		parts = append(parts, "repo:"+r.Owner+"/"+r.Repo)
	}
	if state != githubAnyIssueStateAll {
		parts = append(parts, "is:open")
	}
	switch kind {
	case gitref.ReferenceKindGitHubIssue:
		parts = append(parts, "is:issue")
	case gitref.ReferenceKindGitHubPR:
		parts = append(parts, "is:pr")
	} //exhaustive:ignore Only issue and PR searches receive these qualifiers.
	parts = append(parts, qualifiers...)
	if terms != "" {
		parts = append(parts, terms)
	}
	return parts
}

func (c *githubRefClient) searchExhausted(token string) bool {
	r, ok := c.rateLimit(token, "search")
	return ok && r.Remaining < githubSearchReserve && r.ResetAt.After(c.now())
}

// counts asks the search API for each kind's total_count, one result per
// page. Kinds in known are already counted. Counts are best effort: a low
// search quota or a failed request leaves that kind out instead of failing
// the lane.
func (c *githubRefClient) counts(ctx context.Context, repos []githubRepo, state string, qualifiers []string, terms, token string, known map[gitref.ReferenceKind]int) *githubCounts {
	kinds := []gitref.ReferenceKind{gitref.ReferenceKindGitHubIssue, gitref.ReferenceKindGitHubPR}
	totals := make([]*int, len(kinds))
	var wg sync.WaitGroup
	for i, kind := range kinds {
		if n, ok := known[kind]; ok {
			totals[i] = &n
			continue
		}
		if c.searchExhausted(token) {
			continue
		}
		wg.Add(1)
		go func(i int, kind gitref.ReferenceKind) {
			defer wg.Done()
			var body struct {
				TotalCount int `json:"total_count"`
			}
			q := strings.Join(githubSearchParts(repos, state, kind, qualifiers, terms), " ")
			if err := c.get(ctx, fmt.Sprintf("/search/issues?q=%s&per_page=1", url.QueryEscape(q)), token, &body); err == nil {
				totals[i] = &body.TotalCount
			}
		}(i, kind)
	}
	wg.Wait()
	if totals[0] == nil && totals[1] == nil {
		return nil
	}
	return &githubCounts{Issue: totals[0], PR: totals[1]}
}

// Each repository's issues endpoint paginates independently, even for
// repositories that share a credential. Merge prefixes before slicing.
func (c *githubRefClient) recentPage(ctx context.Context, req githubSearchRequest, page int, want map[gitref.ReferenceKind]bool, token string, grouped bool) (githubSearchResult, error) {
	upstream, size := page, githubPageSize
	filtered := len(want) == 1
	if filtered {
		// The quota fallback mixes issues and pull requests. Fetch the bounded
		// prefix once per repository, then slice only the matching items.
		upstream, size = 1, githubMaxDepth
	} else if grouped || len(req.Repos) > 1 {
		upstream, size = 1, page*githubPageSize
	}
	res, err := c.recent(ctx, req.Repos, req.State, upstream, size, want, token)
	if err != nil {
		return githubSearchResult{}, err
	}
	if page == 1 && !res.Incomplete {
		res.Counts = c.counts(ctx, req.Repos, req.State, nil, "", token, nil)
	}
	if !grouped && (filtered || len(req.Repos) > 1) {
		return mergeRepositoryPages([]repositoryBatch{{page: res}}, page)
	}
	return res, nil
}

// recent lists recently updated items without search quota; the issues
// endpoint returns issues and pull requests together.
func (c *githubRefClient) recent(ctx context.Context, repos []githubRepo, state string, page, size int, want map[gitref.ReferenceKind]bool, token string) (githubSearchResult, error) {
	if state != githubAnyIssueStateAll {
		state = "open"
	}
	res := githubSearchResult{Items: []githubItem{}, Source: string(referenceSearchSourceRecent)}
	var firstErr error
	var succeeded bool
	for _, r := range repos {
		var body []githubIssue
		path := fmt.Sprintf("/repos/%s/%s/issues?state=%s&sort=updated&direction=desc&per_page=%d&page=%d",
			url.PathEscape(r.Owner), url.PathEscape(r.Repo), state, size, page)
		if err := c.get(ctx, path, token, &body); err != nil {
			if ctx.Err() != nil {
				return githubSearchResult{}, ctx.Err()
			}
			if firstErr == nil {
				firstErr = err
			}
			res.Incomplete = true
			continue
		}
		succeeded = true
		if len(body) >= size {
			if page*size < githubMaxDepth {
				res.NextPage = page + 1
			} else if len(want) == 1 {
				res.Incomplete = true
			}
		}
		for _, it := range body {
			if item := it.item(githubTarget{Owner: r.Owner, Repo: r.Repo, Number: it.Number}); want[item.Kind] {
				res.Items = append(res.Items, item)
			}
		}
	}
	if !succeeded && firstErr != nil {
		return githubSearchResult{}, firstErr
	}
	sort.SliceStable(res.Items, func(i, j int) bool { return res.Items[i].UpdatedAt > res.Items[j].UpdatedAt })
	return res, nil
}

func targetFromRepositoryURL(repositoryURL string, number int) (githubTarget, bool) {
	parts := strings.Split(strings.TrimRight(repositoryURL, "/"), "/")
	if len(parts) < 3 || parts[len(parts)-3] != githubURLPartRepos {
		return githubTarget{}, false
	}
	return githubTarget{Owner: parts[len(parts)-2], Repo: parts[len(parts)-1], Number: number}, true
}

var (
	githubQueryTokenRe = regexp.MustCompile(`(\S+?:)?"([^"]*)"|\S+`)
	githubQualifierRe  = regexp.MustCompile(`(?i)^(-?)([a-z]+):(.+)$`)
	githubAnyValue     = regexp.MustCompile(`.+`)
	githubQualifiers   = map[string]*regexp.Regexp{
		"is":    regexp.MustCompile(`(?i)^(open|closed|issue|pr|merged|unmerged|draft|locked|unlocked)$`),
		"state": regexp.MustCompile(`(?i)^(open|closed)$`),
		"type":  regexp.MustCompile(`(?i)^(issue|pr)$`),
		"no":    regexp.MustCompile(`(?i)^(label|assignee|milestone|project)$`),
		"in":    regexp.MustCompile(`(?i)^(title|body|comments)$`),
		"label": githubAnyValue, "author": githubAnyValue, "assignee": githubAnyValue, "mentions": githubAnyValue,
		"involves": githubAnyValue, "commenter": githubAnyValue, "milestone": githubAnyValue,
		"created": githubAnyValue, "updated": githubAnyValue, "closed": githubAnyValue,
	}
)

// splitGitHubQuery passes whitelisted qualifiers through. Scope qualifiers
// are rejected: the search stays on the session's repositories.
func splitGitHubQuery(query string) (string, []string, error) {
	var terms, qualifiers []string
	for _, m := range githubQueryTokenRe.FindAllStringSubmatch(query, -1) {
		tok := m[0]
		if m[1] != "" {
			tok = m[1] + `"` + m[2] + `"`
		}
		q := githubQualifierRe.FindStringSubmatch(tok)
		if q == nil {
			terms = append(terms, tok)
			continue
		}
		key, value := strings.ToLower(q[2]), strings.Trim(q[3], `"`)
		if key == githubSearchQualifierRepo || key == githubSearchQualifierOrg || key == githubSearchQualifierUser {
			return "", nil, &githubError{Code: githubErrInvalid, TextCode: referencecodes.GitHubQualifierScoped, Params: map[string]any{"qualifier": key},
				Msg: "qualifier " + key + ": is not supported; search is scoped to the session's repositories"}
		}
		re, ok := githubQualifiers[key]
		if !ok || !re.MatchString(value) {
			return "", nil, &githubError{Code: githubErrInvalid, TextCode: referencecodes.GitHubQualifierUnsupported, Params: map[string]any{"qualifier": tok},
				Msg: "unsupported qualifier: " + tok}
		}
		if strings.ContainsAny(value, " \t") {
			value = `"` + value + `"`
		}
		qualifiers = append(qualifiers, q[1]+key+":"+value)
	}
	return strings.Join(terms, " "), qualifiers, nil
}
