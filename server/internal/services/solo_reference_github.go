package services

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

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandbox"
)

const (
	githubURLPartDiscussions  = "discussions"
	githubURLPartIssues       = "issues"
	githubURLPartPull         = "pull"
	githubURLPartRepos        = "repos"
	githubSearchQualifierRepo = "repo"
	githubSearchQualifierOrg  = "org"
	githubSearchQualifierUser = "user"
	githubAnyIssueStateAll    = "all"
)

const (
	githubAPIBase        = "https://api.github.com"
	githubCacheTTL       = 60 * time.Second
	githubCacheSize      = 500
	githubRequestTimeout = 3 * time.Second
	githubPageSize       = 20
	githubMaxDepth       = 100
	// githubSearchReserve keeps search calls back so exact lookups still work
	// before GitHub starts rejecting every request.
	githubSearchReserve = 5
)

// githubError is a GitHub failure. Code is the reason references store and the
// picker branches on; TextCode and Params are what the picker translates, and
// Msg is the English fallback logs keep.
type githubError struct {
	Code       githubRefError
	TextCode   apperr.Code
	Params     map[string]any
	Msg        string
	RetryAfter time.Duration
}

func (e *githubError) Error() string { return e.Msg }

// githubPageLimit refuses a search page past the depth GitHub serves.
func githubPageLimit() *githubError {
	return &githubError{Code: githubErrInvalid, TextCode: apperr.GitHubPageLimit, Params: map[string]any{"max": githubMaxDepth},
		Msg: fmt.Sprintf("results stop at item %d", githubMaxDepth)}
}

func githubErrCode(err error) githubRefError {
	var ge *githubError
	if errors.As(err, &ge) {
		return ge.Code
	}
	return githubErrNone
}

// isGitHubDenied reports an access-check failure the credential explains;
// timeouts and rate limits leave the reference unchecked instead.
func isGitHubDenied(err error) bool {
	switch githubErrCode(err) {
	case githubErrNotFound, githubErrUnauthorized, githubErrForbidden:
		return true
	} //exhaustive:ignore Only these GitHub errors classify the reference as denied.
	return false
}

var (
	githubName     = `[A-Za-z0-9_.-]+`
	githubURLRe    = regexp.MustCompile(`(?i)^https?://github\.com/(` + githubName + `)/(` + githubName + `)/(issues|pull|discussions)/(\d+)(?:$|[/?#])`)
	githubShortRe  = regexp.MustCompile(`^(?:(` + githubName + `)/(` + githubName + `))?#(\d+)$`)
	githubRemoteRe = regexp.MustCompile(`(?i)^(?:https?://github\.com/|git@github\.com:|ssh://git@github\.com/)(` + githubName + `)/(` + githubName + `?)(?:\.git)?/?$`)
)

type githubRepo struct {
	Owner, Repo string
}

type githubTarget struct {
	Owner, Repo string
	Number      int
}

func (t githubTarget) String() string { return fmt.Sprintf("%s/%s#%d", t.Owner, t.Repo, t.Number) }

func (t githubTarget) URL(kind models.ReferenceKind) string {
	segment := "issues"
	switch kind {
	case models.ReferenceKindGitHubPR:
		segment = "pull"
	case models.ReferenceKindGitHubDiscussion:
		segment = "discussions"
	} //exhaustive:ignore Only PRs and discussions override the default issues path.
	return fmt.Sprintf("https://github.com/%s/%s/%s/%d", t.Owner, t.Repo, segment, t.Number)
}

func githubURLSegment(text string) string {
	if m := githubURLRe.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
		return strings.ToLower(m[3])
	}
	return ""
}

// parseGitHubTarget accepts a URL, owner/repo#n, or #n when the session has
// exactly one GitHub repository to resolve it against.
func parseGitHubTarget(text string, defaultRepo *githubRepo) (githubTarget, bool) {
	text = strings.TrimSpace(text)
	if m := githubURLRe.FindStringSubmatch(text); m != nil {
		n, err := strconv.Atoi(m[4])
		return githubTarget{Owner: m[1], Repo: m[2], Number: n}, err == nil && n > 0
	}
	m := githubShortRe.FindStringSubmatch(text)
	if m == nil {
		return githubTarget{}, false
	}
	n, err := strconv.Atoi(m[3])
	if err != nil || n <= 0 {
		return githubTarget{}, false
	}
	if m[1] != "" {
		return githubTarget{Owner: m[1], Repo: m[2], Number: n}, true
	}
	if defaultRepo == nil {
		return githubTarget{}, false
	}
	return githubTarget{Owner: defaultRepo.Owner, Repo: defaultRepo.Repo, Number: n}, true
}

// sessionGitHubRepos keeps github.com repositories only; other hosts belong
// to other providers.
func sessionGitHubRepos(repos []models.SessionRepo) []githubRepo {
	var out []githubRepo
	for _, r := range repos {
		m := githubRemoteRe.FindStringSubmatch(strings.TrimSpace(r.RepoURL))
		if m == nil {
			continue
		}
		repo := githubRepo{Owner: m[1], Repo: strings.TrimSuffix(m[2], ".git")}
		dup := false
		for _, x := range out {
			dup = dup || (strings.EqualFold(x.Owner, repo.Owner) && strings.EqualFold(x.Repo, repo.Repo))
		}
		if !dup {
			out = append(out, repo)
		}
	}
	return out
}

// githubItem is one GitHub item as the picker shows it.
type githubItem struct {
	Kind      models.ReferenceKind  `json:"kind"`
	Target    string                `json:"target"`
	Title     string                `json:"title"`
	State     models.ReferenceState `json:"state"`
	URL       string                `json:"url"`
	Comments  int                   `json:"comments"`
	UpdatedAt string                `json:"updatedAt"`
	Repo      string                `json:"repo"`
	Number    int                   `json:"number"`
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
	kind, state := models.ReferenceKindGitHubIssue, models.ReferenceState(it.State)
	if it.PullRequest != nil {
		kind = models.ReferenceKindGitHubPR
		if it.PullRequest.MergedAt != nil && *it.PullRequest.MergedAt != "" {
			state = models.ReferenceStateMerged
		}
	}
	return githubItem{Kind: kind, Target: t.String(), Title: it.Title, State: state, URL: it.HTMLURL, Comments: it.Comments,
		UpdatedAt: it.UpdatedAt, Repo: t.Owner + "/" + t.Repo, Number: t.Number}
}

type githubRateLimit struct {
	Remaining int       `json:"remaining"`
	ResetAt   time.Time `json:"resetAt"`
}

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

func newGitHubRefClient(apiBase string, client *http.Client) *githubRefClient {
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
	return &githubError{Code: githubErrRateLimited, TextCode: apperr.GitHubRateLimited, Params: map[string]any{"seconds": seconds},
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
		return &githubError{Code: githubErrUpstream, TextCode: apperr.GitHubRequestInvalid, Msg: "GitHub request is invalid"}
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
			return &githubError{Code: githubErrTimeout, TextCode: apperr.GitHubTimeout, Params: map[string]any{"timeout": githubRequestTimeout.String()},
				Msg: fmt.Sprintf("GitHub request timed out (%s)", githubRequestTimeout)}
		}
		return &githubError{Code: githubErrUpstream, TextCode: apperr.GitHubFailed, Msg: "GitHub request failed"}
	}
	defer func() { _ = res.Body.Close() }()
	c.track(token, res.Header)
	switch {
	case res.StatusCode == http.StatusNotModified && ok:
		hit.at = c.now()
		c.store(hit)
		return json.Unmarshal(hit.body, out)
	case res.StatusCode == http.StatusNotFound:
		return &githubError{Code: githubErrNotFound, TextCode: apperr.GitHubNotFound, Msg: "GitHub 404: repository not visible or number not found"}
	case res.StatusCode == http.StatusUnauthorized:
		return &githubError{Code: githubErrUnauthorized, TextCode: apperr.GitHubUnauthorized, Msg: "GitHub credential is invalid or expired"}
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests:
		if retry, _ := strconv.Atoi(res.Header.Get("Retry-After")); retry > 0 {
			return githubRateLimited(time.Duration(retry) * time.Second)
		}
		if res.Header.Get("X-Ratelimit-Remaining") == "0" {
			reset, _ := strconv.ParseInt(res.Header.Get("X-Ratelimit-Reset"), 10, 64)
			return githubRateLimited(time.Unix(reset, 0).Sub(c.now()))
		}
		return &githubError{Code: githubErrForbidden, TextCode: apperr.GitHubForbidden, Msg: "GitHub denied access to the repository"}
	case res.StatusCode < 200 || res.StatusCode > 299:
		return &githubError{Code: githubErrUpstream, TextCode: apperr.GitHubStatus, Params: map[string]any{"status": res.StatusCode},
			Msg: fmt.Sprintf("GitHub returned %d", res.StatusCode)}
	}
	var body json.RawMessage
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&body); err != nil {
		return &githubError{Code: githubErrUpstream, TextCode: apperr.GitHubResponseInvalid, Msg: "GitHub response could not be parsed"}
	}
	c.store(githubCacheEntry{key: key, body: body, etag: res.Header.Get("ETag"), at: c.now()})
	return json.Unmarshal(body, out)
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

// githubSearchRequest is one picker query against the session's repositories.
type githubSearchRequest struct {
	Query   string
	Kinds   []string
	State   string
	Page    int
	Repos   []githubRepo
	TokenOf func(githubRepo) string
}

// githubCounts is how many issues and pull requests match the repositories,
// state and query, whatever kind the picker shows. A missing field means the
// count could not be fetched.
type githubCounts struct {
	Issue *int `json:"issue,omitempty"`
	PR    *int `json:"pr,omitempty"`
}

type githubSearchResult struct {
	Items      []githubItem     `json:"items"`
	Total      *int             `json:"total"`
	NextPage   int              `json:"nextPage,omitempty"`
	Incomplete bool             `json:"incomplete,omitempty"`
	Source     string           `json:"source"`
	Hint       referenceHint    `json:"hint,omitempty"`
	RateLimit  *githubRateLimit `json:"rateLimit,omitempty"`
	Counts     *githubCounts    `json:"counts,omitempty"`
}

func wantKinds(kinds []string) map[models.ReferenceKind]bool {
	want := map[models.ReferenceKind]bool{}
	for _, raw := range kinds {
		k := models.ReferenceKind(raw)
		if k == models.ReferenceKindGitHubIssue || k == models.ReferenceKindGitHubPR {
			want[k] = true
		}
	}
	if len(want) == 0 {
		want[models.ReferenceKindGitHubIssue], want[models.ReferenceKindGitHubPR] = true, true
	}
	return want
}

// Search: an exact target is one GET; an empty query for both kinds lists
// recently updated items without search quota; otherwise one page of the
// search API. Counts come with the first page only.
func (c *githubRefClient) Search(ctx context.Context, req githubSearchRequest) (githubSearchResult, error) {
	want := wantKinds(req.Kinds)
	tokenOf := req.TokenOf
	if tokenOf == nil {
		tokenOf = func(githubRepo) string { return "" }
	}
	var defaultRepo *githubRepo
	if len(req.Repos) == 1 {
		defaultRepo = &req.Repos[0]
	}
	query := strings.TrimSpace(req.Query)
	if githubURLSegment(query) == githubURLPartDiscussions {
		return githubSearchResult{Items: []githubItem{}, Source: string(referenceSearchSourceNone)}, nil
	}
	if t, ok := parseGitHubTarget(query, defaultRepo); ok {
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
	if (page-1)*githubPageSize >= githubMaxDepth {
		return githubSearchResult{}, githubPageLimit()
	}
	token := tokenOf(req.Repos[0])
	var kind models.ReferenceKind
	if len(want) == 1 {
		kind = models.ReferenceKindGitHubIssue
		if want[models.ReferenceKindGitHubPR] {
			kind = models.ReferenceKindGitHubPR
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
		if kind == models.ReferenceKindUnset || c.searchExhausted(token) {
			res, err := c.recent(ctx, req.Repos, req.State, page, want, tokenOf)
			if err != nil {
				return githubSearchResult{}, err
			}
			if page == 1 {
				res.Counts = c.counts(ctx, req.Repos, req.State, nil, "", token, nil)
			}
			return res, nil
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
	q := strings.Join(githubSearchParts(req.Repos, req.State, kind, qualifiers, terms), " ")
	path := fmt.Sprintf("/search/issues?q=%s%s&per_page=%d&page=%d", url.QueryEscape(q), sortParam, githubPageSize, page)
	if err := c.get(ctx, path, token, &body); err != nil {
		return githubSearchResult{}, err
	}
	res := githubSearchResult{Items: []githubItem{}, Total: &body.TotalCount, Incomplete: body.IncompleteResults, Source: string(referenceSearchSourceSearch)}
	for _, it := range body.Items {
		t, ok := targetFromRepositoryURL(it.RepoURL, it.Number)
		if !ok {
			continue
		}
		if item := it.item(t); want[item.Kind] {
			res.Items = append(res.Items, item)
		}
	}
	if page*githubPageSize < min(body.TotalCount, githubMaxDepth) {
		res.NextPage = page + 1
	}
	if page == 1 {
		var known map[models.ReferenceKind]int
		if kind != models.ReferenceKindUnset {
			known = map[models.ReferenceKind]int{kind: body.TotalCount}
		}
		res.Counts = c.counts(ctx, req.Repos, req.State, qualifiers, terms, token, known)
	}
	if r, ok := c.rateLimit(token, "search"); ok {
		res.RateLimit = &r
	}
	return res, nil
}

// githubSearchParts builds the search query; kind "" matches both issues and
// pull requests. Listing and counting share it so their numbers agree.
func githubSearchParts(repos []githubRepo, state string, kind models.ReferenceKind, qualifiers []string, terms string) []string {
	parts := make([]string, 0, len(repos)+len(qualifiers)+3)
	for _, r := range repos {
		parts = append(parts, "repo:"+r.Owner+"/"+r.Repo)
	}
	if state != githubAnyIssueStateAll {
		parts = append(parts, "is:open")
	}
	switch kind {
	case models.ReferenceKindGitHubIssue:
		parts = append(parts, "is:issue")
	case models.ReferenceKindGitHubPR:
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
func (c *githubRefClient) counts(ctx context.Context, repos []githubRepo, state string, qualifiers []string, terms, token string, known map[models.ReferenceKind]int) *githubCounts {
	kinds := []models.ReferenceKind{models.ReferenceKindGitHubIssue, models.ReferenceKindGitHubPR}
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
		go func(i int, kind models.ReferenceKind) {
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

// recent lists recently updated items without search quota; the issues
// endpoint returns issues and pull requests together.
func (c *githubRefClient) recent(ctx context.Context, repos []githubRepo, state string, page int, want map[models.ReferenceKind]bool, tokenOf func(githubRepo) string) (githubSearchResult, error) {
	if state != githubAnyIssueStateAll {
		state = "open"
	}
	res := githubSearchResult{Items: []githubItem{}, Source: string(referenceSearchSourceRecent)}
	for _, r := range repos[:min(len(repos), 3)] {
		var body []githubIssue
		path := fmt.Sprintf("/repos/%s/%s/issues?state=%s&sort=updated&direction=desc&per_page=%d&page=%d",
			url.PathEscape(r.Owner), url.PathEscape(r.Repo), state, githubPageSize, page)
		if err := c.get(ctx, path, tokenOf(r), &body); err != nil {
			return githubSearchResult{}, err
		}
		if len(body) >= githubPageSize && page*githubPageSize < githubMaxDepth {
			res.NextPage = page + 1
		}
		for _, it := range body {
			if item := it.item(githubTarget{Owner: r.Owner, Repo: r.Repo, Number: it.Number}); want[item.Kind] {
				res.Items = append(res.Items, item)
			}
		}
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
			return "", nil, &githubError{Code: githubErrInvalid, TextCode: apperr.GitHubQualifierScoped, Params: map[string]any{"qualifier": key},
				Msg: "qualifier " + key + ": is not supported; search is scoped to the session's repositories"}
		}
		re, ok := githubQualifiers[key]
		if !ok || !re.MatchString(value) {
			return "", nil, &githubError{Code: githubErrInvalid, TextCode: apperr.GitHubQualifierUnsupported, Params: map[string]any{"qualifier": tok},
				Msg: "unsupported qualifier: " + tok}
		}
		if strings.ContainsAny(value, " \t") {
			value = `"` + value + `"`
		}
		qualifiers = append(qualifiers, q[1]+key+":"+value)
	}
	return strings.Join(terms, " "), qualifiers, nil
}

// githubToken picks the credential the sandbox's git-credentials helper would
// use for owner/repo among the scope's repositories: an exact repository scope
// beats a host scope; the first equal match wins. A credential that no longer
// resolves is skipped. Empty means anonymous.
func (s *SoloService) githubToken(row *models.SoloSession, owner, repo string) string {
	if s.sbx == nil || s.sbx.gitCredential == nil {
		return ""
	}
	_, repoCreds := s.sbx.repoGit(row.Repos)
	var credentials []sandbox.GitCredential
	for _, rc := range repoCreds {
		if resolved, err := runtime.ResolveRepoCredentials([]runtime.RepoCredential{rc}, s.sbx.gitCredential); err == nil {
			credentials = append(credentials, resolved...)
		}
	}
	return pickGitHubToken(credentials, owner, repo)
}

func pickGitHubToken(credentials []sandbox.GitCredential, owner, repo string) string {
	hostToken := ""
	for _, c := range credentials {
		if c.Kind != sandbox.RepoCredentialGitHubHTTPS {
			continue
		}
		host, path := githubScope(c.Scope)
		if host != "github.com" {
			continue
		}
		if path == "" {
			if hostToken == "" {
				hostToken = c.Secret
			}
			continue
		}
		if strings.EqualFold(path, owner+"/"+repo) {
			return c.Secret
		}
	}
	return hostToken
}

func githubScope(scope string) (host, path string) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return "github.com", ""
	}
	if !strings.Contains(scope, "://") {
		return strings.ToLower(scope), ""
	}
	u, err := url.Parse(scope)
	if err != nil {
		return "", ""
	}
	return strings.ToLower(u.Host), strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
}

func (s *SoloService) githubClient() *githubRefClient {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.github == nil {
		s.github = newGitHubRefClient(githubAPIBase, nil)
	}
	return s.github
}

// SetGitHubAPIForTest points reference lookups at a fake GitHub API.
func (s *SoloService) SetGitHubAPIForTest(base string, client *http.Client) {
	s.mu.Lock()
	s.github = newGitHubRefClient(base, client)
	s.mu.Unlock()
}

func githubReferenceCommands(l lang.Tag, ref models.MessageReference) string {
	t, ok := parseGitHubTarget(ref.Target, nil)
	if !ok {
		return ""
	}
	repo := t.Owner + "/" + t.Repo
	if ref.Kind == models.ReferenceKindGitHubDiscussion {
		return githubDiscussionCommand(t)
	}
	target := prompts.Args{"Number": t.Number, "Repo": repo}
	if ref.Kind == models.ReferenceKindGitHubPR {
		return prompts.Text(l, prompts.ReferenceGitHubPRCommands, target)
	}
	return prompts.Text(l, prompts.ReferenceGitHubIssueCommands, target)
}

func renderGitHubReference(l lang.Tag, ref models.MessageReference) string {
	label := "issue"
	switch ref.Kind {
	case models.ReferenceKindGitHubPR:
		label = "PR"
	case models.ReferenceKindGitHubDiscussion:
		label = "Discussion"
	} //exhaustive:ignore Only PRs and discussions override the default issue label.
	commands := githubReferenceCommands(l, ref)
	if ref.Access == models.ReferenceAccessDenied {
		warning := prompts.Text(l, prompts.ReferenceGitHubDenied, prompts.Args{"Label": label, "Target": ref.Target, "Error": githubDeniedReason(l, ref.Error)})
		if ref.Kind == models.ReferenceKindGitHubDiscussion {
			return warning + prompts.Text(l, prompts.ReferenceGitHubTryPublic, prompts.Args{"Commands": commands})
		}
		return warning
	}
	return prompts.Text(l, prompts.ReferenceGitHubEntry, prompts.Args{"Label": label, "Target": ref.Target, "Title": ref.Title, "URL": ref.URL, "Commands": commands})
}

// githubDeniedReason renders the denial code a reference stores. References
// pinned before codes were stored keep their message, which passes through.
func githubDeniedReason(l lang.Tag, reason string) string {
	switch reason {
	case string(githubErrNotFound):
		return prompts.Text(l, prompts.ReferenceGitHubReasonNotFound, nil)
	case string(githubErrUnauthorized):
		return prompts.Text(l, prompts.ReferenceGitHubReasonUnauthorized, nil)
	case string(githubErrForbidden):
		return prompts.Text(l, prompts.ReferenceGitHubReasonForbidden, nil)
	default:
		return reason
	}
}

func githubReferenceHint(l lang.Tag, ref models.MessageReference) string {
	commands := prompts.Args{"Commands": githubReferenceCommands(l, ref)}
	if ref.Kind == models.ReferenceKindGitHubDiscussion {
		return prompts.Text(l, prompts.ReferenceGitHubDiscussionHint, commands)
	}
	return prompts.Text(l, prompts.ReferenceGitHubHint, commands)
}
