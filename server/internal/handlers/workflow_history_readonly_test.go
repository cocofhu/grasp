package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestHistoricalWorkflowRunStaysReadOnly(t *testing.T) {
	hn := newHarness(t)
	const workflowID = "archived-workflow"
	const id = "archived-run"
	const path = "/api/runs/" + id
	seedPublishedWorkflow(t, hn, workflowID)
	key := createAPIKey(t, hn, workflowID, "history")
	for _, row := range []any{
		&models.Run{ID: id, WorkflowID: workflowID, Status: models.RunStatusCancelled, Title: "retained"},
		&models.StateRun{RunID: id, NodeID: "previous", Status: models.NodeRunStatusCompleted, Iteration: 2},
		&models.Artifact{ID: "archived-product", WorkflowID: workflowID, RunID: id, NodeID: "previous", Name: "plan.md", Content: "old plan", Kind: models.ArtifactKindMarkdown},
		&models.Run{ID: "recent-run", WorkflowID: workflowID, ExecutionVersion: models.RunExecutionSession, Status: models.RunStatusCompleted, SessionFlow: &models.RunSessionFlow{Owner: "admin"}},
	} {
		if err := hn.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	admin := workflowMemberCookie(t, hn, "operator", true)
	for _, request := range []struct{ method, url string }{
		{http.MethodPatch, path + "/title"}, {http.MethodPost, path + "/resume"}, {http.MethodPost, path + "/cancel"},
		{http.MethodPut, path + "/keep-alive"}, {http.MethodDelete, path}, {http.MethodDelete, "/api/artifacts/archived-product"},
	} {
		w := hn.doWithCookie(request.method, request.url, map[string]string{"title": "overwritten"}, admin)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d", request.method, request.url, w.Code)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/runs/"+id+"/cancel", nil)
	r.Header.Set("Authorization", "Bearer "+key)
	hn.r.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("v1 cancellation: %d", w.Code)
	}
	if deleted := hn.do(http.MethodDelete, "/api/workflows/"+workflowID, nil); deleted.Code != http.StatusOK {
		t.Fatalf("delete workflow: %d %s", deleted.Code, deleted.Body.String())
	}
	if _, ok := hn.h.Runs.Get("recent-run"); ok {
		t.Fatal("session run survived workflow removal")
	}
	for url, fragment := range map[string]string{path: "retained", path + "/artifacts": "plan.md", "/api/artifacts/archived-product/content": "old plan"} {
		got := hn.do(http.MethodGet, url, nil)
		if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), fragment) || strings.Contains(got.Body.String(), "workflowSession") {
			t.Errorf("%s: %d %s", url, got.Code, got.Body.String())
		}
	}
	if visits := hn.h.Runs.States(id); len(visits) != 1 || visits[0].Iteration != 2 {
		t.Fatal("historical visit was lost")
	}
}
