package github

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
)

func TestRecentKindPaginationAcrossRepositories(t *testing.T) {
	for _, kind := range []gitref.ReferenceKind{gitref.ReferenceKindGitHubIssue, gitref.ReferenceKindGitHubPR} {
		t.Run(string(kind), func(t *testing.T) {
			checkFilteredRecent(t, kind)
		})
	}
}

func checkFilteredRecent(t *testing.T, kind gitref.ReferenceKind) {
	var rows []string
	for i := 1; i <= githubMaxDepth; i++ {
		pr := ""
		if (i <= githubPageSize) == (kind == gitref.ReferenceKindGitHubIssue) {
			pr = `,"pull_request":{}`
		}
		rows = append(rows, fmt.Sprintf(`{"number":%d,"title":"row"%s}`, i, pr))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		n := 0
		switch r.URL.Path {
		case "/repos/org/one/issues":
			n = 45
		case "/repos/org/full/issues":
			n = len(rows)
		case "/repos/org/empty/issues":
		default:
			t.Errorf("unexpected request %s", r.URL)
			return
		}
		_, _ = fmt.Fprintf(w, "[%s]", strings.Join(rows[min((page-1)*size, n):min(page*size, n)], ","))
	}))
	defer srv.Close()
	c := NewReferenceClient(srv.URL, srv.Client())
	for _, token := range []string{"one", "empty", ""} {
		c.track(token, http.Header{"X-Ratelimit-Resource": {"search"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {fmt.Sprint(time.Now().Add(time.Minute).Unix())}})
	}
	repos := []githubRepo{{Owner: "org", Repo: "one"}, {Owner: "org", Repo: "empty"}}
	req := githubSearchRequest{Kinds: []string{string(kind)}}
	for _, tc := range []struct {
		n       int
		resolve func(githubRepo) string
	}{{1, nil}, {2, nil}, {2, func(r githubRepo) string { return r.Repo }}} {
		req.Repos = repos[:tc.n]
		req.Page = 1
		for page, want := range []int{20, 5} {
			got, err := c.Search(t.Context(), req, tc.resolve)
			if err != nil || got.Incomplete || len(got.Items) != want || got.NextPage != []int{2, 0}[page] {
				t.Fatalf("page %d: %+v %v", page+1, got, err)
			}
			for i, item := range got.Items {
				if item.Target != fmt.Sprintf("org/one#%d", 21+page*githubPageSize+i) {
					t.Fatalf("out of order %s", item.Target)
				}
			}
			req.Page = got.NextPage
		}
	}
	req.Repos = []githubRepo{{Owner: "org", Repo: "full"}}
	got, err := c.Search(t.Context(), req, nil)
	if err != nil || !got.Incomplete {
		t.Fatalf("truncated prefix: %+v %v", got, err)
	}
}
