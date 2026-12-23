package github

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestTransientGraphQL(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, `{"errors":[{"type":"INTERNAL","message":"temporary error"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"repository":{"discussion":{"number":4,"title":"recovered"}}}}`)
	}))
	defer server.Close()
	c := NewReferenceClient(server.URL, server.Client())
	target := githubTarget{Owner: "test", Repo: "example", Number: 4}
	_, first := c.ExactDiscussion(t.Context(), target, "")
	next, second := c.ExactDiscussion(t.Context(), target, "")
	cached, third := c.ExactDiscussion(t.Context(), target, "")
	if third != nil || cached.Title != "recovered" || calls.Load() != 2 {
		t.Fatalf("expected a successful retry and a cache hit: title=%s err=%v requests=%d", cached.Title, third, calls.Load())
	}
	if first == nil || second != nil || next.Title != "recovered" {
		t.Fatal("unsuccessful GraphQL response reused on retry")
	}
}
