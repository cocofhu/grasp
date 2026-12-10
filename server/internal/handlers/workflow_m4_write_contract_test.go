package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/models"
)

func TestM4WorkflowWritesAndCatalog(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const workflows = "/api/workflows"
	const id = "workflow-writes"
	const item = workflows + "/" + id
	const alternate = "workflow-other"
	stamp := time.Date(2026, time.August, 2, 13, 0, 0, 0, time.UTC)

	unauthenticated := httptest.NewRecorder()
	hn.r.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodGet, workflows+"/catalog", nil))
	contract.record("anonymous_catalog", unauthenticated, http.StatusUnauthorized)
	contract.request("empty_catalog", http.MethodGet, workflows+"/catalog", nil, http.StatusOK)

	nodes := []models.Node{
		{ID: "in", Type: models.NodeTypeInput, Label: "Entry"},
		{ID: "out", Type: models.NodeTypeOutput, Label: "Exit"},
	}
	edges := []models.Edge{{ID: "edge", Source: "in", Target: "out"}}
	graph := models.Graph{Nodes: nodes, Edges: edges, Language: "en"}
	seedM4HTTPRows(t, hn,
		&workflowtest.Definition{ID: alternate, Name: "Other", Graph: graph, Version: 1, CreatedAt: stamp, UpdatedAt: stamp},
		&workflowtest.Version{WorkflowID: alternate, Version: 1, Name: "Other", Graph: graph,
			NodeCount: len(nodes), Source: workflowapi.VersionSourceSave, CreatedAt: stamp},
	)
	contract.request("catalog", http.MethodGet, workflows+"/catalog", nil, http.StatusOK)

	current := func(id string) workflowtest.Definition {
		t.Helper()
		var row workflowtest.Definition
		if err := hn.db.First(&row, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	version := func(id string, n int) workflowtest.Version {
		t.Helper()
		var row workflowtest.Version
		if err := hn.db.First(&row, "workflow_id = ? AND version = ?", id, n).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	payload := map[string]any{
		"id": id, "name": "Workflow writes", "description": "First version",
		"nodes": nodes, "edges": edges, "language": "en", "showOnHome": true,
	}
	contract.request("invalid_create_body", http.MethodPost, workflows, 1, http.StatusBadRequest)
	contract.request("missing_copy_preview", http.MethodGet, workflows+"/missing/copy-preview", nil, http.StatusNotFound)
	contract.request("missing_copy", http.MethodPost, workflows+"/missing/copy", map[string]string{"name": "Missing copy"}, http.StatusNotFound)
	contract.request("missing_publish", http.MethodPost, workflows+"/missing/publish", nil, http.StatusNotFound)
	contract.request("missing_home", http.MethodPatch, workflows+"/missing/home-visibility", map[string]bool{"showOnHome": true}, http.StatusNotFound)

	started := time.Now()
	reply := contract.request("create", http.MethodPost, workflows, payload, http.StatusOK)
	created := current(id)
	m4HTTPRequestTime(t, reply, "updatedAt", created.UpdatedAt, started, time.Now())
	if created.Version != 1 || created.PublishedVersion != 0 || created.ShowOnHome ||
		version(id, 1).Source != workflowapi.VersionSourceSave {
		t.Fatalf("created workflow: %+v", created)
	}

	payload["id"] = alternate
	delete(payload, "showOnHome")
	reply = contract.request("no_op_put_uses_path_id", http.MethodPut, item, payload, http.StatusOK)
	noOp := current(id)
	if noOp.Version != 1 || !noOp.UpdatedAt.Equal(created.UpdatedAt) || current(alternate).Name != "Other" {
		t.Fatalf("no-op save changed stored state: %+v", noOp)
	}
	m4HTTPRequestTime(t, reply, "updatedAt", noOp.UpdatedAt, created.UpdatedAt, created.UpdatedAt)

	payload["name"] = "Other"
	contract.request("duplicate_name", http.MethodPut, item, payload, http.StatusConflict)
	payload["name"] = "Workflow writes"
	payload["description"] = "Second version"
	started = time.Now()
	reply = contract.request("edit_creates_version", http.MethodPut, item, payload, http.StatusOK)
	edited := current(id)
	m4HTTPRequestTime(t, reply, "updatedAt", edited.UpdatedAt, started, time.Now())
	if edited.Version != 2 || edited.PublishedVersion != 0 || version(id, 2).Description != "Second version" {
		t.Fatalf("saved workflow: %+v", edited)
	}

	assertM4WorkflowPublishAndCopy(t, contract, current, version, item, id)

	contract.assertGolden("workflow_m4_write_contract.json")
}

func assertM4WorkflowPublishAndCopy(t *testing.T, contract *m4HTTPContract, current func(string) workflowtest.Definition, version func(string, int) workflowtest.Version, item, id string) {
	t.Helper()
	contract.request("missing_home_value", http.MethodPatch, item+"/home-visibility", map[string]any{}, http.StatusBadRequest)
	started := time.Now()
	reply := contract.request("home_visibility_only", http.MethodPatch, item+"/home-visibility", map[string]bool{"showOnHome": true}, http.StatusOK)
	visible := current(id)
	m4HTTPRequestTime(t, reply, "updatedAt", visible.UpdatedAt, started, time.Now())
	if !visible.ShowOnHome || visible.Version != 2 || visible.PublishedVersion != 0 {
		t.Fatalf("home update: %+v", visible)
	}
	reply = contract.request("publish", http.MethodPost, item+"/publish", nil, http.StatusOK)
	published := current(id)
	publishedVersion := version(id, 2)
	if published.Version != 2 || published.PublishedVersion != 2 || publishedVersion.PublishedAt == nil || version(id, 1).PublishedAt != nil {
		t.Fatalf("publication state: workflow %+v, version %+v", published, publishedVersion)
	}
	m4HTTPRequestTime(t, reply, "updatedAt", published.UpdatedAt, visible.UpdatedAt, visible.UpdatedAt)
	reply = contract.request("repeat_publish", http.MethodPost, item+"/publish", nil, http.StatusOK)
	m4HTTPRequestTime(t, reply, "updatedAt", current(id).UpdatedAt, visible.UpdatedAt, visible.UpdatedAt)
	if repeated := version(id, 2).PublishedAt; repeated == nil || !repeated.Equal(*publishedVersion.PublishedAt) {
		t.Fatalf("repeat publish changed the publication time: %v", repeated)
	}

	contract.request("copy_preview", http.MethodGet, item+"/copy-preview", nil, http.StatusOK)
	contract.request("copy_duplicate_name", http.MethodPost, item+"/copy", map[string]string{"name": "Other"}, http.StatusConflict)
	started = time.Now()
	copied := contract.request("copy", http.MethodPost, item+"/copy", map[string]string{"name": "Workflow copy"}, http.StatusCreated).(map[string]any)
	copyID, _ := copied["id"].(string)
	if !strings.HasPrefix(copyID, "wf-") || len(copyID) != 11 {
		t.Fatalf("copy ID = %q", copyID)
	}
	if _, err := strconv.ParseUint(strings.TrimPrefix(copyID, "wf-"), 16, 32); err != nil {
		t.Fatalf("copy ID = %q: %v", copyID, err)
	}
	copiedRow := current(copyID)
	if copiedRow.Version != 1 || copiedRow.PublishedVersion != 0 || copiedRow.ShowOnHome || version(copyID, 1).Source != workflowapi.VersionSourceSave {
		t.Fatalf("copy state: %+v", copiedRow)
	}
	m4HTTPRequestTime(t, copied, "updatedAt", copiedRow.UpdatedAt, started, time.Now())
	copied["id"] = "<generated-workflow-id>"
}

func TestM4WorkflowDeleteRollbackContract(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const id = "workflow-delete"
	const path = "/api/workflows/" + id
	stamp := time.Date(2026, time.August, 2, 14, 0, 0, 0, time.UTC)
	graph := models.Graph{Nodes: []models.Node{{ID: "in", Type: models.NodeTypeInput}, {ID: "out", Type: models.NodeTypeOutput}}}
	seedM4HTTPRows(t, hn,
		&workflowtest.Definition{ID: id, Name: "Delete", Version: 1, PublishedVersion: 1, Graph: graph, CreatedAt: stamp, UpdatedAt: stamp},
		&workflowtest.Version{WorkflowID: id, Version: 1, Name: "Delete", Graph: graph, NodeCount: len(graph.Nodes), Source: workflowapi.VersionSourceSave, CreatedAt: stamp},
		&models.Run{ID: "delete-running", WorkflowID: id, Status: models.RunStatusRunning, StartedAt: stamp},
		&models.Run{ID: "delete-completed", WorkflowID: id, Status: models.RunStatusCompleted, StartedAt: stamp},
		&models.Run{ID: "keep-run", WorkflowID: "other", Status: models.RunStatusRunning, StartedAt: stamp},
		&models.StateRun{RunID: "delete-running", NodeID: "node"},
		&models.StateRun{RunID: "keep-run", NodeID: "node"},
		&models.RunVariable{RunID: "delete-running", Name: "FLAG"},
		&models.Artifact{ID: "delete-artifact", RunID: "delete-completed", Name: "artifact"},
		&models.Gate{RunID: "delete-running", NodeID: "node", RequestedAt: stamp},
		&models.ReactConversation{RunID: "delete-completed", NodeID: "node"},
		&models.PreviewIssue{ID: "keep-preview", RunID: "delete-completed", NodeID: "node"},
	)
	if reply := hn.do(http.MethodPost, path+"/api-keys", map[string]string{"name": "Retained key"}); reply.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", reply.Code, reply.Body)
	}
	assertCounts := func(deleted bool) {
		t.Helper()
		cascaded := []struct {
			table, where string
			initial      int64
		}{
			{"workflow_defs", "id = 'workflow-delete'", 1},
			{"workflow_versions", "workflow_id = 'workflow-delete'", 1},
			{"runs", "workflow_id = 'workflow-delete'", 2},
			{"state_runs", "run_id = 'delete-running'", 1},
			{"run_variables", "run_id = 'delete-running'", 1},
			{"artifacts", "run_id = 'delete-completed'", 1},
			{"gates", "run_id = 'delete-running'", 1},
			{"react_conversations", "run_id = 'delete-completed'", 1},
		}
		for _, row := range cascaded {
			want := row.initial
			if deleted {
				want = 0
			}
			var count int64
			if err := hn.db.Table(row.table).Where(row.where).Count(&count).Error; err != nil || count != want {
				t.Fatalf("%s: count %d, want %d, error %v", row.table, count, want, err)
			}
		}
		kept := []struct{ table, where string }{
			{"runs", "id = 'keep-run'"}, {"state_runs", "run_id = 'keep-run'"},
			{"preview_issues", "id = 'keep-preview'"}, {"workflow_api_keys", "workflow_id = 'workflow-delete'"},
		}
		for _, row := range kept {
			var count int64
			if err := hn.db.Table(row.table).Where(row.where).Count(&count).Error; err != nil || count != 1 {
				t.Fatalf("%s: retained count %d, error %v", row.table, count, err)
			}
		}
	}
	if err := hn.db.Exec(`CREATE TRIGGER fail_workflow_delete_m4 BEFORE DELETE ON workflow_defs
		WHEN OLD.id = 'workflow-delete' BEGIN SELECT RAISE(ABORT, 'test workflow delete failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	contract.request("failed_delete", http.MethodDelete, path, nil, http.StatusInternalServerError)
	assertCounts(false)
	contract.request("get_after_rollback", http.MethodGet, path, nil, http.StatusOK)
	if err := hn.db.Exec("DROP TRIGGER fail_workflow_delete_m4").Error; err != nil {
		t.Fatal(err)
	}
	contract.request("successful_delete", http.MethodDelete, path, nil, http.StatusOK)
	assertCounts(true)
	contract.request("deleted_workflow", http.MethodGet, path, nil, http.StatusNotFound)
	contract.request("repeat_delete", http.MethodDelete, path, nil, http.StatusOK)
	contract.assertGolden("workflow_m4_delete_contract.json")
}
