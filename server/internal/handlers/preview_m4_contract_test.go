package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	previewtest "github.com/cocofhu/grasp/internal/preview/previewtest"

	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
)

func TestM4PreviewRegistryAndIssues(t *testing.T) {
	hn := newHarness(t)
	stamp := time.Date(2025, time.January, 2, 12, 0, 0, 0, time.UTC)
	const run = "m4-preview"
	seedM4HTTPRows(t, hn, &models.Run{ID: run, WorkflowID: "wf-preview", WorkflowName: "Preview fixture", Status: models.RunStatusRunning})
	preview := services.NewPreviewService(hn.db, hn.h.Sbx.Manager())
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)
	contract := newM4HTTPContract(t, hn)
	const node = "/api/runs/" + run + "/nodes/node"
	const issues = node + "/preview-issues"
	contract.request("preview_empty", http.MethodGet, node+"/preview", nil, http.StatusOK)
	if err := preview.ReplacePreview(mcp.PreviewPort{
		RunID: run, NodeID: "node", Port: 3000, Label: "Initial",
		Host: "http://127.0.0.1:3000", ProxyURL: "/preview/m4-preview/node/3000/", Healthy: true, RegisteredAt: stamp,
	}); err != nil {
		t.Fatal(err)
	}
	contract.request("preview_registered", http.MethodGet, node+"/preview", nil, http.StatusOK)
	if err := preview.ReplacePreview(mcp.PreviewPort{
		RunID: run, NodeID: "node", Port: 3001, Label: "Replacement",
		Host: "http://127.0.0.1:3001", ProxyURL: "/preview/m4-preview/node/3001/", Healthy: false, RegisteredAt: stamp.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	contract.request("preview_replaced", http.MethodGet, node+"/preview", nil, http.StatusOK)
	if _, found := preview.GetPreviewPort(run, "node", 3000); found {
		t.Fatal("replaced port remains registered")
	}
	contract.request("issues_empty", http.MethodGet, issues, nil, http.StatusOK)
	contract.request("issue_empty", http.MethodPost, issues, map[string]string{"body": "   "}, http.StatusBadRequest)
	contract.request("issue_bad_json", http.MethodPost, issues, "invalid object", http.StatusBadRequest)
	missingStart := time.Now()
	missing := contract.request("issue_run_missing", http.MethodPost, "/api/runs/missing/nodes/node/preview-issues", map[string]string{"body": "note"}, http.StatusOK).(map[string]any)
	missingEnd := time.Now()
	missingID, _ := missing["id"].(string)
	var missingRow models.PreviewIssue
	if err := hn.db.First(&missingRow, "id = ?", missingID).Error; err != nil {
		t.Fatal(err)
	}
	if missingID == "" || missingRow.RunID != "missing" || missingRow.WorkflowID != "" {
		t.Fatalf("feedback row for missing run has id=%q, run=%q, workflow=%q", missingID, missingRow.RunID, missingRow.WorkflowID)
	}
	m4HTTPRequestTime(t, missing, "createdAt", missingRow.CreatedAt, missingStart, missingEnd)
	missing["id"] = "<persisted-preview-issue-id>"
	before := time.Now()
	created := contract.request("issue_create_trim", http.MethodPost, issues, map[string]any{
		"body": "   layout is misaligned   ", "selector": " .card ", "port": 3001,
	}, http.StatusOK)
	after := time.Now()
	createdMap, ok := created.(map[string]any)
	if !ok {
		t.Fatalf("issue response = %#v", created)
	}
	id, _ := createdMap["id"].(string)
	if id == "" {
		t.Fatal("created issue id is empty")
	}
	var row models.PreviewIssue
	if err := hn.db.First(&row, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	if row.Body != "layout is misaligned" || row.Selector != ".card" || row.Port != 3001 {
		t.Fatalf("persisted description, selector and port = %q, %q, %d", row.Body, row.Selector, row.Port)
	}
	m4HTTPRequestTime(t, createdMap, "createdAt", row.CreatedAt, before, after)
	createdMap["id"] = "<persisted-preview-issue-id>"
	contract.request("issue_other_node_delete", http.MethodDelete, "/api/runs/"+run+"/nodes/other/preview-issues/"+id, nil, http.StatusOK)
	list := contract.request("issues_list", http.MethodGet, issues, nil, http.StatusOK).(map[string]any)
	items, ok := list["issues"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("issues after deleting by the other node = %#v", list["issues"])
	}
	item := items[0].(map[string]any)
	if item["id"] != id {
		t.Fatalf("listed issue id = %#v, want %q", item["id"], id)
	}
	m4HTTPRequestTime(t, item, "createdAt", row.CreatedAt, before, after)
	item["id"] = "<persisted-preview-issue-id>"
	contract.request("issue_delete", http.MethodDelete, issues+"/"+id, nil, http.StatusOK)
	contract.request("issues_after_delete", http.MethodGet, issues, nil, http.StatusOK)
	hn.h.Issues = nil
	contract.request("issues_no_service", http.MethodGet, issues, nil, http.StatusOK)
	contract.request("issue_create_no_service", http.MethodPost, issues, map[string]string{"body": "note"}, http.StatusServiceUnavailable)
	contract.request("issue_delete_no_service", http.MethodDelete, issues+"/gone", nil, http.StatusServiceUnavailable)
	contract.assertGolden("preview_m4_registry_issues_contract.json")
}

func TestM4PreviewLiveRead(t *testing.T) {
	hn := newHarness(t)
	seedInboxReview(t, hn, "m4-preview-live", "review", true)
	stamp := time.Date(2025, time.January, 2, 12, 0, 0, 0, time.UTC)
	seedM4HTTPRows(t, hn, &previewtest.LiveSession{
		ID: "m4-live-older", RunID: "m4-preview-live", NodeID: "review", Owner: "fixture-owner",
		Mode: "replace", Prompt: "first", State: models.LiveStateReady, CreatedAt: stamp, UpdatedAt: stamp,
	}, &previewtest.LiveSession{
		ID: "m4-live-newer", RunID: "m4-preview-live", NodeID: "review", Owner: "fixture-owner",
		Mode: "replace", Prompt: "second", State: models.LiveStateDiscarded, CreatedAt: stamp.Add(time.Minute), UpdatedAt: stamp.Add(time.Minute),
	})
	contract := newM4HTTPContract(t, hn)
	const node = "/api/runs/m4-preview-live/nodes/review"
	const list = "/public/approvals/live-sessions"
	const discard = "/public/approvals/live-discard-all"
	contract.request("private_live_all", http.MethodGet, node+"/live-sessions", nil, http.StatusOK)
	contract.request("private_live_missing", http.MethodGet, "/api/runs/unknown/nodes/review/live-sessions", nil, http.StatusOK)
	tokenFor := func(permission string) string {
		t.Helper()
		resp := hn.do(http.MethodPost, node+"/share-link", map[string]string{"permissionPreset": permission, "ttlTier": "24h"})
		if resp.Code != http.StatusOK {
			t.Fatalf("create share %q = %d: %s", permission, resp.Code, resp.Body.String())
		}
		share := parseJSON(t, resp)
		addr, _ := share["url"].(string)
		_, token, ok := strings.Cut(addr, "#t=")
		if !ok || token == "" {
			t.Fatalf("share response omitted the credential")
		}
		return token
	}
	token := tokenFor("full")
	contract.record("public_live_invalid", hn.doPublic(http.MethodGet, list, nil, map[string]string{headerShareToken: "invalid"}), http.StatusOK)
	contract.record("public_live_full", hn.doPublic(http.MethodGet, list, nil, map[string]string{headerShareToken: token}), http.StatusOK)
	contract.record("public_live_csrf", hn.doPublic(http.MethodPost, discard, map[string]string{"token": token}, nil), http.StatusForbidden)
	headers := map[string]string{headerShareRequest: "1", "Origin": "http://" + publicHost}
	contract.record("public_live_bad_body", hn.doPublic(http.MethodPost, discard, "invalid object", headers), http.StatusBadRequest)
	contract.record("public_live_discard_disabled_with_existing", hn.doPublic(http.MethodPost, discard, map[string]string{"token": token}, headers), http.StatusBadRequest)
	contract.assertGolden("preview_m4_live_read_contract.json")
}

func TestM4PreviewProxyMethods(t *testing.T) {
	hn := newHarness(t)
	const path = "/preview/m4-proxy/node/3000/"
	const invalid = "/preview/m4-proxy/node/bad/"
	expect := func(method, target string, status int, body string) {
		t.Helper()
		response := httptest.NewRecorder()
		req := httptest.NewRequest(method, target, nil)
		hn.r.ServeHTTP(response, req)
		if response.Code != status || response.Body.String() != body {
			t.Fatalf("%s %s = %d %q, want %d %q", method, target, response.Code, response.Body.String(), status, body)
		}
	}
	expect(http.MethodGet, path, http.StatusServiceUnavailable, "preview unavailable")
	hn.h.Preview = services.NewPreviewService(hn.db, nil)
	hn.host.SetPreviewStore(hn.h.Preview)
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodTrace, http.MethodConnect} {
		expect(method, invalid, http.StatusBadRequest, "bad port")
		expect(method, path, http.StatusNotFound, "preview not registered")
	}
}
