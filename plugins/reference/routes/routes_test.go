package routes

import (
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

func TestSearchQuery(t *testing.T) {
	q := searchQuery(httptest.NewRequest("GET", "/?lane=conversation&q=login&state=open&kind=github_pr&page=2", nil))
	if q.Lane != chatref.SearchLaneConversation || q.Query != "login" || q.State != "open" || q.Page != 2 || !slices.Equal(q.Kinds, []string{"github_pr"}) {
		t.Fatalf("query %+v", q)
	}
	if q := searchQuery(httptest.NewRequest("GET", "/?page=bad", nil)); q.Page != 0 || len(q.Kinds) != 0 {
		t.Fatalf("defaults %+v", q)
	}
}
