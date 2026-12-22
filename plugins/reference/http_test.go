package reference

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/plugin"
	"github.com/cocofhu/grasp/plugins/reference/api"
)

func TestSearchRoutesServeTheResolvedScope(t *testing.T) {
	var seen struct {
		scope conversationwire.ReferenceScope
		query conversationwire.ReferenceSearchQuery
	}
	failure := errors.New("search failed")
	conversation := api.Actions{SearchPage: func(_ context.Context, scope conversationwire.ReferenceScope, q conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error) {
		seen.scope, seen.query = scope, q
		if q.Query == "fail" {
			return conversationwire.SearchResult{}, failure
		}
		return conversationwire.SearchResult{}, nil
	}}
	m := &module{}
	m.registry.Register(conversationwire.ConversationReference, api.Entry{Lane: conversationwire.ConversationLane, Source: conversation, Key: api.ScopedKey})
	host, err := plugin.Load(routeFixture{m})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, r := range host.Routes() {
		if r.Method != http.MethodGet || r.New() {
			t.Fatalf("route %+v", r)
		}
		paths = append(paths, r.Path)
	}
	if !slices.Equal(paths, searchRoutes) {
		t.Fatalf("routes = %v", paths)
	}

	var failed error
	request := func(target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r = r.WithContext(plugin.WithClaim(r.Context(), plugin.Claim[conversationwire.ReferenceScope]{
			Value: conversationwire.ReferenceScope{UserID: "alice"},
			Fail:  func(err error) { failed = err },
		}))
		w := httptest.NewRecorder()
		m.serveSearch(w, r)
		return w
	}
	w := request("/?lane=conversation&q=login&state=open&kind=github_pr&page=2")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("search: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	want := conversationwire.ReferenceSearchQuery{Lane: conversationwire.ConversationLane, Query: "login", State: "open", Kinds: []string{"github_pr"}, Page: 2}
	if seen.scope.UserID != "alice" || seen.query.Query != want.Query || seen.query.State != want.State ||
		seen.query.Page != want.Page || !slices.Equal(seen.query.Kinds, want.Kinds) || seen.query.Lane != want.Lane {
		t.Fatalf("search saw %+v", seen)
	}
	if request("/?lane=conversation&q=fail"); !errors.Is(failed, failure) {
		t.Fatalf("failure = %v", failed)
	}

	w = httptest.NewRecorder()
	m.serveSearch(w, httptest.NewRequest(http.MethodGet, "/?lane=conversation", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("unresolved scope: %d", w.Code)
	}
}

type routeFixture struct{ m *module }

func (routeFixture) Name() string                    { return "reference" }
func (f routeFixture) Register(h *plugin.Host) error { return f.m.handleSearch(h) }
