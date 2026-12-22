package codehostingtest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// GitHub serves the few API paths reference lookups use.
type GitHub struct {
	Mu       sync.Mutex
	hits     map[string]int
	Auth     []string
	Queries  []string
	Counted  []string
	SearchRL string
	Handler  func(w http.ResponseWriter, r *http.Request) bool
}

func NewGitHub(t *testing.T) (*GitHub, *httptest.Server) {
	f := &GitHub{hits: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.Mu.Lock()
		f.hits[r.URL.Path]++
		f.Auth = append(f.Auth, r.Header.Get("Authorization"))
		handler := f.Handler
		f.Mu.Unlock()
		if handler != nil && handler(w, r) {
			return
		}
		switch {
		case r.URL.Path == "/repos/acme/web/issues/7":
			if r.Header.Get("If-None-Match") == `"v7"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"v7"`)
			w.Header().Set("X-Ratelimit-Remaining", "4999")
			_, _ = fmt.Fprint(w, `{"number":7,"title":"Fix login","state":"closed","html_url":"https://github.com/acme/web/pull/7","comments":3,"updated_at":"2026-10-01T00:00:00Z","pull_request":{"merged_at":"2026-10-02T00:00:00Z"}}`)
		case r.URL.Path == "/repos/acme/web/issues/3":
			_, _ = fmt.Fprint(w, `{"number":3,"title":"Bug","state":"open","html_url":"https://github.com/acme/web/issues/3","comments":1}`)
		case r.URL.Path == "/repos/acme/secret/issues/1":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/repos/acme/web/issues":
			_, _ = fmt.Fprint(w, `[{"number":3,"title":"Bug","state":"open","updated_at":"2026-10-03"},{"number":8,"title":"PR","state":"open","updated_at":"2026-10-04","pull_request":{}}]`)
		case r.URL.Path == "/repos/acme/api/issues":
			_, _ = fmt.Fprint(w, `[{"number":1,"title":"API","state":"open","updated_at":"2026-10-05"}]`)
		case r.URL.Path == "/search/issues":
			f.Mu.Lock()
			if r.URL.Query().Get("per_page") == "1" {
				f.Counted = append(f.Counted, r.URL.Query().Get("q"))
			} else {
				f.Queries = append(f.Queries, r.URL.Query().Get("q"))
			}
			rl := f.SearchRL
			f.Mu.Unlock()
			w.Header().Set("X-Ratelimit-Resource", "search")
			if rl == "" {
				rl = "29"
			}
			w.Header().Set("X-Ratelimit-Remaining", rl)
			w.Header().Set("X-Ratelimit-Reset", fmt.Sprint(time.Now().Add(time.Minute).Unix()))
			_, _ = fmt.Fprint(w, `{"total_count":45,"incomplete_results":false,"items":[`+
				`{"number":3,"title":"Bug","state":"open","repository_url":"https://api.github.com/repos/acme/web"},`+
				`{"number":9,"title":"PR","state":"open","repository_url":"https://api.github.com/repos/acme/web","pull_request":{}},`+
				`{"number":1,"title":"odd","state":"open","repository_url":"nope"}]}`)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *GitHub) Count(path string) int {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	return f.hits[path]
}
