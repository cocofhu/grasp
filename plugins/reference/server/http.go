package reference

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/plugin"
	"github.com/cocofhu/grasp/internal/reference/api"
)

// searchRoutes are the core's @ picker endpoints. The core registers them
// with their authentication and resolves the caller scope.
var searchRoutes = []string{
	"/api/solo/sessions/:id/references/search",
	"/api/solo/references/search",
	"/api/workflows/:id/references/search",
	"/api/runs/:id/nodes/:nodeId/references/search",
	"/embed-api/solo/:runId/references/search",
	"/embed-api/runs/:id/nodes/:nodeId/references/search",
	"/public/approvals/app/references/search",
}

// handleSearch claims the @ picker endpoints. One lane per request, so a slow
// GitHub query never delays session results.
func (m *module) handleSearch(h *plugin.Host) error {
	search := http.HandlerFunc(m.serveSearch)
	for _, path := range searchRoutes {
		if err := h.Handle(http.MethodGet, path, search); err != nil {
			return err
		}
	}
	return nil
}

func (m *module) serveSearch(w http.ResponseWriter, r *http.Request) {
	claim, ok := plugin.ClaimFrom[api.Scope](r.Context())
	if !ok {
		http.Error(w, "reference scope was not resolved", http.StatusInternalServerError)
		return
	}
	res, err := m.Search(r.Context(), claim.Value, searchQuery(r))
	if err != nil {
		claim.Fail(err)
		return
	}
	body, err := json.Marshal(res)
	if err != nil {
		claim.Fail(errors.Join(errors.New("encode reference search result"), err))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func searchQuery(r *http.Request) api.SearchQuery {
	values := r.URL.Query()
	page, _ := strconv.Atoi(values.Get("page"))
	q := api.SearchQuery{Lane: conversationwire.SearchLane(values.Get("lane")), Query: values.Get("q"), State: values.Get("state"), Page: page}
	if kind := values.Get("kind"); kind != "" {
		q.Kinds = []string{kind}
	}
	return q
}
