package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	"github.com/cocofhu/grasp/plugins/code-hosting/codehostingtest"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

func TestParseGitHubTargets(t *testing.T) {
	def := &githubRepo{Owner: "acme", Repo: "web"}
	for _, tc := range []struct {
		in   string
		def  *githubRepo
		want string
		ok   bool
	}{
		{"https://github.com/acme/web/pull/12/files", nil, "acme/web#12", true},
		{"http://github.com/a/b/issues/3", nil, "a/b#3", true},
		{"https://github.com/a/b/discussions/42#discussioncomment-7", nil, "a/b#42", true},
		{"acme/api#5", nil, "acme/api#5", true},
		{"#5", def, "acme/web#5", true},
		{"#5", nil, "", false},
		{"#0", def, "", false},
		{"acme/web#99999999999999999999", nil, "", false},
		{"hello", def, "", false},
	} {
		got, ok := hostingapi.ParseGitHubTarget(tc.in, tc.def)
		if ok != tc.ok || (ok && got.String() != tc.want) {
			t.Errorf("%q: %v %v", tc.in, got, ok)
		}
	}
	tgt := githubTarget{Owner: "a", Repo: "b", Number: 2}
	if tgt.URL(gitref.ReferenceKindGitHubPR) != "https://github.com/a/b/pull/2" || tgt.URL(gitref.ReferenceKindGitHubIssue) != "https://github.com/a/b/issues/2" {
		t.Fatal("target URLs")
	}
	repos := hostingapi.GitHubRepositories([]reporef.SessionRepo{
		{RepoURL: "https://github.com/acme/web.git"}, {RepoURL: "git@github.com:ACME/web"}, {RepoURL: "ssh://git@github.com/acme/api"},
		{RepoURL: "https://gitlab.com/acme/x"},
	})
	if len(repos) != 2 || repos[0] != (githubRepo{Owner: "acme", Repo: "web"}) || repos[1] != (githubRepo{Owner: "acme", Repo: "api"}) {
		t.Fatalf("session repos: %+v", repos)
	}
	if _, ok := targetFromRepositoryURL("https://api.github.com/repos/a/b", 1); !ok {
		t.Fatal("repository url")
	}
}

func TestGitHubDiscussionSearchUsesGraphQLAndRepositoryCredentials(t *testing.T) {
	fake, upstream := codehostingtest.NewGitHub(t)
	fake.Handler = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/graphql" || r.Method != http.MethodPost {
			t.Errorf("unexpected GitHub request: %s %s", r.Method, r.URL.Path)
			return false
		}
		var body struct {
			Query     string
			Variables struct {
				Query  string
				First  int
				Owner  string
				Repo   string
				Number int
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return false
		}
		v := body.Variables
		if r.Header.Get("Authorization") != "Bearer repo-token" {
			t.Error("missing repository credential")
		}
		if v.Number > 0 {
			if v.Owner != "acme" || v.Repo != "web" || v.Number != 42 || !strings.Contains(body.Query, "discussion(number: $number)") {
				t.Errorf("wrong lookup: %+v", body)
			}
			_, _ = fmt.Fprint(w, `{"data":{"repository":{"discussion":{"number":42,"title":"Release decision","closed":true,"comments":{"totalCount":2}}}}}`)
			return true
		}
		if !strings.Contains(body.Query, "type: DISCUSSION") || !strings.Contains(v.Query, `repo:acme/web is:open "release decision"`) || v.First != githubPageSize {
			t.Errorf("wrong scoped search: %+v", body)
		}
		_, _ = fmt.Fprint(w, `{"data":{"search":{"discussionCount":23,"nodes":[`+
			`{"number":42,"title":"Release decision","closed":false,"comments":{"totalCount":2},"repository":{"nameWithOwner":"acme/web"}},`+
			`{"number":99,"title":"Foreign discussion","repository":{"nameWithOwner":"acme/foreign"}}]}}}`)
		return true
	}
	client := NewReferenceClient(upstream.URL, upstream.Client())
	ctx := context.Background()
	req := githubSearchRequest{Repos: []githubRepo{{Owner: "acme", Repo: "web"}}, Query: "release decision", State: "open"}
	tokenOf := func(githubRepo) string { return "repo-token" }
	found, err := client.SearchDiscussions(ctx, req, tokenOf)
	if err != nil || len(found.Items) != 1 || found.Items[0].Kind != gitref.ReferenceKindGitHubDiscussion ||
		found.Items[0].Comments != 2 || found.Total == nil || *found.Total != 23 || found.NextPage != 2 {
		t.Fatalf("discussion search: %+v %v", found, err)
	}
	req.Query = "https://github.com/acme/web/discussions/42"
	found, err = client.SearchDiscussions(ctx, req, tokenOf)
	if err != nil || found.Source != "exact" || len(found.Items) != 1 || found.Items[0].URL != req.Query || found.Items[0].State != "closed" {
		t.Fatalf("discussion lookup: %+v %v", found, err)
	}
	tokenOf = func(githubRepo) string { return "" }
	found, err = client.SearchDiscussions(ctx, req, tokenOf)
	if err != nil || len(found.Items) != 0 || found.Hint == "" || fake.Count("/graphql") != 2 {
		t.Fatalf("unbound credential: %+v %v", found, err)
	}
}

func TestSplitGitHubQuery(t *testing.T) {
	terms, quals, err := splitGitHubQuery(`login bug label:"needs review" -author:bot is:open`)
	if err != nil || terms != "login bug" || strings.Join(quals, ",") != `label:"needs review",-author:bot,is:open` {
		t.Fatalf("%q %q %v", terms, quals, err)
	}
	for _, q := range []string{"repo:x/y bug", "org:acme", "user:me", "is:nonsense", "sort:updated"} {
		if _, _, err := splitGitHubQuery(q); hostingapi.GitHubErrorCode(err) != githubErrInvalid {
			t.Errorf("%q accepted: %v", q, err)
		}
	}
}

func TestGitHubExactCachesAndMapsErrors(t *testing.T) {
	f, srv := codehostingtest.NewGitHub(t)
	c := NewReferenceClient(srv.URL, srv.Client())
	now := time.Now()
	c.now = func() time.Time { return now }
	ctx := context.Background()

	item, err := c.Exact(ctx, githubTarget{Owner: "acme", Repo: "web", Number: 7}, "tok")
	if err != nil || item.Kind != gitref.ReferenceKindGitHubPR || item.State != "merged" || item.Title != "Fix login" || item.Repo != "acme/web" {
		t.Fatalf("exact: %+v %v", item, err)
	}
	if _, err := c.Exact(ctx, githubTarget{Owner: "acme", Repo: "web", Number: 7}, "tok"); err != nil || f.Count("/repos/acme/web/issues/7") != 1 {
		t.Fatalf("fresh cache must not refetch: %d %v", f.Count("/repos/acme/web/issues/7"), err)
	}
	now = now.Add(2 * githubCacheTTL)
	if item, err := c.Exact(ctx, githubTarget{Owner: "acme", Repo: "web", Number: 7}, "tok"); err != nil || item.Title != "Fix login" || f.Count("/repos/acme/web/issues/7") != 2 {
		t.Fatalf("revalidated with 304: %+v %v", item, err)
	}
	if _, err := c.Exact(ctx, githubTarget{Owner: "acme", Repo: "web", Number: 7}, "other"); err != nil || f.Count("/repos/acme/web/issues/7") != 3 {
		t.Fatal("cache is per credential")
	}
	if f.Auth[0] != "Bearer tok" {
		t.Fatalf("auth header: %q", f.Auth[0])
	}
	if _, err := c.Exact(ctx, githubTarget{Owner: "acme", Repo: "secret", Number: 1}, ""); hostingapi.GitHubErrorCode(err) != githubErrNotFound || !hostingapi.GitHubAccessDenied(err) {
		t.Fatalf("404: %v", err)
	}

	for _, tc := range []struct {
		name   string
		write  func(w http.ResponseWriter)
		code   githubRefError
		denied bool
	}{
		{"401", func(w http.ResponseWriter) { w.WriteHeader(401) }, githubErrUnauthorized, true},
		{"403", func(w http.ResponseWriter) { w.WriteHeader(403) }, githubErrForbidden, true},
		{"retry-after", func(w http.ResponseWriter) { w.Header().Set("Retry-After", "7"); w.WriteHeader(429) }, githubErrRateLimited, false},
		{"exhausted", func(w http.ResponseWriter) {
			w.Header().Set("X-Ratelimit-Remaining", "0")
			w.Header().Set("X-Ratelimit-Reset", fmt.Sprint(now.Add(30*time.Second).Unix()))
			w.WriteHeader(403)
		}, githubErrRateLimited, false},
		{"500", func(w http.ResponseWriter) { w.WriteHeader(502) }, githubErrUpstream, false},
		{"bad json", func(w http.ResponseWriter) { _, _ = fmt.Fprint(w, "{") }, githubErrUpstream, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.Mu.Lock()
			f.Handler = func(w http.ResponseWriter, r *http.Request) bool { tc.write(w); return true }
			f.Mu.Unlock()
			_, err := c.Exact(ctx, githubTarget{Owner: "x", Repo: "y", Number: 1}, "")
			if hostingapi.GitHubErrorCode(err) != tc.code || hostingapi.GitHubAccessDenied(err) != tc.denied {
				t.Fatalf("%v", err)
			}
		})
	}
	f.Mu.Lock()
	f.Handler = func(w http.ResponseWriter, r *http.Request) bool { time.Sleep(200 * time.Millisecond); return false }
	f.Mu.Unlock()
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := c.Exact(short, githubTarget{Owner: "x", Repo: "y", Number: 2}, ""); hostingapi.GitHubErrorCode(err) != githubErrTimeout {
		t.Fatalf("timeout: %v", err)
	}
	dead := NewReferenceClient("http://127.0.0.1:1", nil)
	if _, err := dead.Exact(ctx, githubTarget{Owner: "x", Repo: "y", Number: 2}, ""); hostingapi.GitHubErrorCode(err) != githubErrUpstream {
		t.Fatalf("unreachable: %v", err)
	}
	if _, err := NewReferenceClient("://", nil).Exact(ctx, githubTarget{Owner: "x", Repo: "y", Number: 2}, ""); hostingapi.GitHubErrorCode(err) != githubErrUpstream {
		t.Fatalf("bad base: %v", err)
	}
	if hostingapi.GitHubErrorCode(fmt.Errorf("plain")) != "" {
		t.Fatal("plain errors have no code")
	}
}

func TestGitHubCacheEvictsOldest(t *testing.T) {
	c := NewReferenceClient("http://x", nil)
	for i := 0; i <= githubCacheSize; i++ {
		c.store(githubCacheEntry{key: fmt.Sprint(i), body: []byte("{}")})
	}
	c.store(githubCacheEntry{key: "1", body: []byte("[]")})
	if _, ok := c.cached("0"); ok {
		t.Fatal("oldest entry kept")
	}
	if hit, ok := c.cached("1"); !ok || string(hit.body) != "[]" || c.order.Len() != githubCacheSize {
		t.Fatal("update in place")
	}
}

func TestGitHubSearchModes(t *testing.T) {
	f, srv := codehostingtest.NewGitHub(t)
	c := NewReferenceClient(srv.URL, srv.Client())
	ctx := context.Background()
	web := []githubRepo{{Owner: "acme", Repo: "web"}}

	res, err := c.Search(ctx, githubSearchRequest{Query: "#3", Repos: web}, nil)
	if err != nil || res.Source != "exact" || len(res.Items) != 1 || *res.Total != 1 {
		t.Fatalf("exact #n: %+v %v", res, err)
	}
	res, _ = c.Search(ctx, githubSearchRequest{Query: "acme/web#3", Kinds: []string{string(gitref.ReferenceKindGitHubPR)}}, nil)
	if len(res.Items) != 0 {
		t.Fatal("exact target filtered by kind")
	}
	if _, err := c.Search(ctx, githubSearchRequest{Query: "acme/secret#1"}, nil); hostingapi.GitHubErrorCode(err) != githubErrNotFound {
		t.Fatalf("exact error: %v", err)
	}
	if res, _ := c.Search(ctx, githubSearchRequest{Query: "bug"}, nil); res.Source != "none" || res.Hint == "" {
		t.Fatalf("no repos: %+v", res)
	}
	res, err = c.Search(ctx, githubSearchRequest{Repos: []githubRepo{{Owner: "acme", Repo: "web"}, {Owner: "acme", Repo: "api"}}}, nil)
	if err != nil || res.Source != "recent" || len(res.Items) != 3 || res.Items[0].Title != "API" {
		t.Fatalf("recent: %+v %v", res, err)
	}
	if res, _ := c.Search(ctx, githubSearchRequest{Query: "x", Repos: web}, nil); res.Hint == "" || len(res.Items) != 0 {
		t.Fatalf("short query: %+v", res)
	}
	if _, err := c.Search(ctx, githubSearchRequest{Query: "repo:a/b x", Repos: web}, nil); hostingapi.GitHubErrorCode(err) != githubErrInvalid {
		t.Fatalf("scope qualifier: %v", err)
	}
	if _, err := c.Search(ctx, githubSearchRequest{Query: "bug", Repos: web, Page: 6}, nil); hostingapi.GitHubErrorCode(err) != githubErrInvalid {
		t.Fatalf("depth: %v", err)
	}

	res, err = c.Search(ctx, githubSearchRequest{Query: "bug", Repos: web, Kinds: []string{string(gitref.ReferenceKindGitHubPR)}}, func(githubRepo) string { return "t" })
	if err != nil || res.Source != "search" || len(res.Items) != 1 || res.Items[0].Number != 9 || res.NextPage != 2 || res.RateLimit == nil || res.RateLimit.Remaining != 29 {
		t.Fatalf("search: %+v %v", res, err)
	}
	if q := f.Queries[len(f.Queries)-1]; q != "repo:acme/web is:open is:pr bug" {
		t.Fatalf("query: %q", q)
	}
	res, _ = c.Search(ctx, githubSearchRequest{Query: "is:closed", Repos: web, State: "all", Kinds: []string{string(gitref.ReferenceKindGitHubIssue)}, Page: 3}, nil)
	if q := f.Queries[len(f.Queries)-1]; q != "repo:acme/web is:issue is:closed" || res.NextPage != 0 {
		t.Fatalf("qualifier-only query: %q next=%d", q, res.NextPage)
	}
	f.Mu.Lock()
	f.SearchRL = "1"
	f.Mu.Unlock()
	_, _ = c.Search(ctx, githubSearchRequest{Query: "again", Repos: web}, nil)
	if _, err := c.Search(ctx, githubSearchRequest{Query: "reserve", Repos: web}, nil); hostingapi.GitHubErrorCode(err) != githubErrRateLimited {
		t.Fatalf("reserve guard: %v", err)
	}
	f.Mu.Lock()
	f.Handler = func(w http.ResponseWriter, r *http.Request) bool { w.WriteHeader(500); return true }
	f.Mu.Unlock()
	c2 := NewReferenceClient(srv.URL, srv.Client())
	if _, err := c2.Search(ctx, githubSearchRequest{Repos: web}, nil); err == nil {
		t.Fatal("recent error")
	}
	if _, err := c2.Search(ctx, githubSearchRequest{Query: "bug", Repos: web}, nil); err == nil {
		t.Fatal("search error")
	}
}

func TestGitHubSearchCountsAndRecentPaging(t *testing.T) {
	fixture := &pagingFixture{searchRL: "29"}
	srv := httptest.NewServer(fixture)
	t.Cleanup(srv.Close)
	ctx := context.Background()
	web := []githubRepo{{Owner: "acme", Repo: "web"}}
	c := NewReferenceClient(srv.URL, srv.Client())
	res, err := c.Search(ctx, githubSearchRequest{Repos: web, State: "open"}, nil)
	if err != nil || res.Source != "recent" || searchCounts(res) != "6/5" || res.NextPage != 0 || len(res.Items) != 2 {
		t.Fatalf("recent open: %+v %v", res, err)
	}
	sort.Strings(fixture.counted)
	if strings.Join(fixture.counted, ",") != "repo:acme/web is:open is:issue,repo:acme/web is:open is:pr" {
		t.Fatalf("count queries: %q", fixture.counted)
	}
	if len(fixture.lists) != 1 || fixture.lists[0] != "state=open&sort=updated&direction=desc&per_page=20&page=1" {
		t.Fatalf("recent path: %q", fixture.lists)
	}

	fixture.reset()
	if _, err := c.Search(ctx, githubSearchRequest{Repos: web, State: "open"}, nil); err != nil || len(fixture.lists)+len(fixture.counted) != 0 {
		t.Fatalf("cached within ttl: %q %q %v", fixture.lists, fixture.counted, err)
	}

	res, _ = c.Search(ctx, githubSearchRequest{Repos: web, State: "all"}, nil)
	sort.Strings(fixture.counted)
	if searchCounts(res) != "16/15" || strings.Join(fixture.counted, ",") != "repo:acme/web is:issue,repo:acme/web is:pr" || !strings.HasPrefix(fixture.lists[0], "state=all&") {
		t.Fatalf("recent all: %s %q %q", searchCounts(res), fixture.counted, fixture.lists)
	}

	fixture.mu.Lock()
	fixture.onlyPRs = true
	fixture.mu.Unlock()
	fixture.reset()
	issueTab := githubSearchRequest{Repos: web, State: "all", Kinds: []string{string(gitref.ReferenceKindGitHubIssue)}}
	res, err = c.Search(ctx, issueTab, nil)
	if err != nil || res.Source != "search" || len(res.Items) != 1 || res.Items[0].Kind != gitref.ReferenceKindGitHubIssue || len(fixture.lists) != 0 {
		t.Fatalf("single kind empty query lists that kind: %+v %q %v", res, fixture.lists, err)
	}
	if fixture.main[0] != "repo:acme/web is:issue" || !strings.Contains(fixture.mainRaw[0], "&sort=updated&order=desc&per_page=20&page=1") {
		t.Fatalf("single kind empty query: %q %q", fixture.main, fixture.mainRaw)
	}
	if searchCounts(res) != "3/15" || strings.Contains(strings.Join(fixture.counted, ","), "is:issue") {
		t.Fatalf("single kind empty query reuses total: %s %q", searchCounts(res), fixture.counted)
	}
	fixture.reset()
	issueTab.Page = 2
	if res, _ := c.Search(ctx, issueTab, nil); res.Counts != nil || len(fixture.counted) != 0 || !strings.HasSuffix(fixture.mainRaw[0], "&page=2") {
		t.Fatalf("later pages skip counts: %+v %q %q", res, fixture.counted, fixture.mainRaw)
	}
	fixture.mu.Lock()
	fixture.onlyPRs = false
	fixture.mu.Unlock()

	fixture.reset()
	res, err = c.Search(ctx, githubSearchRequest{Query: "bug", Repos: web, Kinds: []string{string(gitref.ReferenceKindGitHubPR)}}, nil)
	if err != nil || searchCounts(res) != "1/3" || len(fixture.counted) != 1 || fixture.counted[0] != "repo:acme/web is:open is:issue bug" || fixture.main[0] != "repo:acme/web is:open is:pr bug" {
		t.Fatalf("single kind search reuses total: %s %q %q %v", searchCounts(res), fixture.counted, fixture.main, err)
	}
	if res, _ := c.Search(ctx, githubSearchRequest{Query: "#3", Repos: web}, nil); res.Counts != nil {
		t.Fatal("exact has no counts")
	}
	if res, _ := c.Search(ctx, githubSearchRequest{Query: "x", Repos: web}, nil); res.Counts != nil {
		t.Fatal("hint has no counts")
	}
	fixture.checkRecentPaging(t, srv, web)
}

type pagingFixture struct {
	mu                            sync.Mutex
	lists, counted, main, mainRaw []string
	fullPage, onlyPRs, countErr   bool
	searchRL                      string
}

func (fixture *pagingFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	switch r.URL.Path {
	case "/repos/acme/web/issues":
		fixture.lists = append(fixture.lists, r.URL.RawQuery)
		n := 2
		if fixture.fullPage {
			n = githubPageSize
		}
		items := make([]string, n)
		for i := range items {
			pr := ""
			if i%2 == 1 || fixture.onlyPRs {
				pr = `,"pull_request":{}`
			}
			items[i] = fmt.Sprintf(`{"number":%d,"title":"T","state":"open","updated_at":"2026-10-%02d"%s}`, i+1, i+1, pr)
		}
		_, _ = fmt.Fprint(w, "["+strings.Join(items, ",")+"]")
	case "/search/issues":
		q := r.URL.Query().Get("q")
		w.Header().Set("X-Ratelimit-Resource", "search")
		w.Header().Set("X-Ratelimit-Remaining", fixture.searchRL)
		w.Header().Set("X-Ratelimit-Reset", fmt.Sprint(time.Now().Add(time.Minute).Unix()))
		if r.URL.Query().Get("per_page") != "1" {
			fixture.main, fixture.mainRaw = append(fixture.main, q), append(fixture.mainRaw, r.URL.RawQuery)
			item := `{"number":9,"title":"PR","state":"open","repository_url":"https://api.github.com/repos/acme/web","pull_request":{}}`
			if strings.Contains(q, "is:issue") {
				item = `{"number":4,"title":"Issue","state":"open","repository_url":"https://api.github.com/repos/acme/web"}`
			}
			_, _ = fmt.Fprint(w, `{"total_count":3,"items":[`+item+`]}`)
			return
		}
		fixture.counted = append(fixture.counted, q)
		if fixture.countErr {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		n := 6
		if strings.Contains(q, "is:pr") {
			n = 5
		}
		if strings.Contains(q, "bug") {
			n = 1
		}
		if !strings.Contains(q, "is:open") {
			n += 10
		}
		_, _ = fmt.Fprintf(w, `{"total_count":%d,"items":[]}`, n)
	default:
		w.WriteHeader(http.StatusInternalServerError)
	}
}

func (fixture *pagingFixture) reset() {
	fixture.mu.Lock()
	fixture.lists, fixture.counted, fixture.main, fixture.mainRaw = nil, nil, nil, nil
	fixture.mu.Unlock()
}

func searchCounts(res githubSearchResult) string {
	if res.Counts == nil {
		return "nil"
	}
	s := func(p *int) string {
		if p == nil {
			return "-"
		}
		return fmt.Sprint(*p)
	}
	return s(res.Counts.Issue) + "/" + s(res.Counts.PR)
}

func (fixture *pagingFixture) checkRecentPaging(t *testing.T, srv *httptest.Server, web []githubRepo) {
	t.Helper()
	ctx := t.Context()
	fixture.mu.Lock()
	fixture.fullPage = true
	fixture.mu.Unlock()
	fixture.reset()
	c := NewReferenceClient(srv.URL, srv.Client())
	res, _ := c.Search(ctx, githubSearchRequest{Repos: web}, nil)
	if res.NextPage != 2 || len(res.Items) != githubPageSize || res.Items[0].UpdatedAt != "2026-10-20" {
		t.Fatalf("full page: next=%d items=%d", res.NextPage, len(res.Items))
	}
	res, _ = c.Search(ctx, githubSearchRequest{Repos: web, Page: 2}, nil)
	if fixture.lists[1] != "state=open&sort=updated&direction=desc&per_page=20&page=2" || res.NextPage != 3 || res.Counts != nil {
		t.Fatalf("page 2: %q next=%d", fixture.lists, res.NextPage)
	}
	res, _ = c.Search(ctx, githubSearchRequest{Repos: web, Page: githubMaxDepth / githubPageSize}, nil)
	if res.NextPage != 0 {
		t.Fatalf("depth cap: next=%d", res.NextPage)
	}

	fixture.mu.Lock()
	fixture.countErr = true
	fixture.mu.Unlock()
	c = NewReferenceClient(srv.URL, srv.Client())
	res, err := c.Search(ctx, githubSearchRequest{Repos: web}, nil)
	if err != nil || res.Counts != nil || len(res.Items) == 0 {
		t.Fatalf("count failure is soft: %+v %v", res, err)
	}

	fixture.mu.Lock()
	fixture.countErr, fixture.searchRL = false, "1"
	fixture.mu.Unlock()
	c = NewReferenceClient(srv.URL, srv.Client())
	_, _ = c.Search(ctx, githubSearchRequest{Query: "bug", Repos: web, Kinds: []string{string(gitref.ReferenceKindGitHubIssue)}}, nil)
	fixture.reset()
	res, err = c.Search(ctx, githubSearchRequest{Repos: web}, nil)
	if err != nil || res.Counts != nil || len(fixture.counted) != 0 {
		t.Fatalf("low quota skips counts: %+v %q %v", res, fixture.counted, err)
	}
	res, err = c.Search(ctx, githubSearchRequest{Repos: web, Kinds: []string{string(gitref.ReferenceKindGitHubIssue)}}, nil)
	if err != nil || res.Source != "recent" || len(fixture.main) != 0 {
		t.Fatalf("low quota lists one kind without search: %+v %q %v", res, fixture.main, err)
	}
}
