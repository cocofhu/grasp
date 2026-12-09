package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/identity"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/inbox"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/router"
)

func TestInboxTransportHTTPContract(t *testing.T) {
	h := newHarness(t)
	at := time.Date(2026, 1, 5, 4, 3, 2, 0, time.UTC)
	seedM4HTTPRows(t, h,
		&models.Run{
			ID: "wire-start", Status: models.RunStatusRunning, StartedAt: at,
			Graph:        models.Graph{Nodes: []models.Node{{ID: "question", Type: models.NodeTypeAgent, Caps: testClarifyCaps, Label: "Start"}}},
			FirstMessage: &models.CompositeText{Text: "  Opening message  "},
		},
		&models.StateRun{RunID: "wire-start", NodeID: "question", NodeType: models.NodeTypeAgent, Iteration: 1, Status: models.NodeRunStatusRunning},
	)
	wire := newM4HTTPContract(t, h)
	for _, test := range []struct {
		name   string
		path   string
		status int
	}{
		{"starting", "/api/runs/wire-start/nodes/question/context?iteration=1", http.StatusOK},
		{"starting_whitespace_node_compat", "/api/runs/wire-start/nodes/%20/context?iteration=1&nodeId=question", http.StatusOK},
		{"starting_list", "/api/pending-nodes", http.StatusOK},
		{"bad_page_size", "/api/pending-nodes?pageSize=bad", http.StatusBadRequest},
		{"large_page_size", "/api/pending-nodes?pageSize=101", http.StatusBadRequest},
		{"iteration_required", "/api/runs/wire-start/nodes/question/context", http.StatusBadRequest},
		{"iteration_invalid", "/api/runs/wire-start/nodes/question/context?iteration=0", http.StatusBadRequest},
		{"node_id_required", "/api/runs/wire-start/nodes/%20/context?iteration=1", http.StatusBadRequest},
	} {
		wire.request(test.name, http.MethodGet, test.path, nil, test.status)
	}

	secured := &handlers.Handlers{Auth: &auth.HTTP{}, APIKeys: identity.NewWorkflowAPIKeys(nil, nil)}
	platform := router.New(secured, func() *config.Config { return &config.Config{} })
	for _, route := range []struct{ name, path string }{
		{"list", "/api/pending-nodes"},
		{"context", "/api/runs/wire-start/nodes/question/context?iteration=1"},
	} {
		for _, site := range []struct {
			name   string
			status int
		}{{"same-origin", http.StatusUnauthorized}, {"cross-site", http.StatusForbidden}} {
			req := httptest.NewRequest(http.MethodGet, route.path, nil)
			req.Header.Set("Sec-Fetch-Site", site.name)
			res := httptest.NewRecorder()
			platform.ServeHTTP(res, req)
			wire.record(route.name+"_"+site.name, res, site.status)
		}
	}
	wire.assertGolden("inbox_transport_http_contract.json")
}

type emptyInboxReader struct{ inbox.Reader }

func (emptyInboxReader) PendingInboxItems(string, []string, int, int) ([]any, int) {
	return nil, 0
}

func TestInboxListPreservesEmptyItemsFromReader(t *testing.T) {
	h := newHarness(t)
	h.h.Inbox = emptyInboxReader{h.h.Inbox}
	wire := newM4HTTPContract(t, h)
	body := inboxContractObject(t, wire.request("empty_reader", http.MethodGet, "/api/pending-nodes", nil, http.StatusOK))
	items, ok := body["items"].([]any)
	if !ok || len(items) != 0 {
		t.Fatalf("items = %#v, want an empty array", body["items"])
	}
}
