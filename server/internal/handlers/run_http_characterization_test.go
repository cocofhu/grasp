package handlers_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
)

func TestM4RunHTTPContract(t *testing.T) {
	hn := newHarness(t)
	stamp := time.Date(2025, time.January, 2, 12, 0, 0, 0, time.UTC)
	latest := stamp.Add(time.Hour)
	seedM4HTTPRows(t, hn,
		&models.Run{ID: "run-a", WorkflowID: "m4-workflow", WorkflowName: "Recorded workflow", WorkflowVersion: 4,
			Status: models.RunStatusCompleted, Trigger: models.TriggerManual, Title: "Original title", Priority: 3,
			Tags: []string{"fixture", "release"}, Inputs: map[string]any{"topic": "example"},
			Graph:    models.Graph{Nodes: []models.Node{{ID: "result", Type: models.NodeTypeOutput, Label: "Result"}}},
			Progress: 1, DurationSec: 32, StartedAt: stamp, CreatedAt: stamp, LastActivityAt: &latest},
		&models.Run{ID: "run-b", WorkflowID: "m4-workflow", WorkflowName: "Recorded workflow", WorkflowVersion: 3,
			Status: models.RunStatusFailed, Trigger: models.TriggerManual, Tags: []string{"fixture"},
			StartedAt: stamp.Add(-time.Hour), CreatedAt: stamp.Add(-time.Hour)},
		&models.Run{ID: "run-other", WorkflowID: "m4-other", WorkflowName: "Other workflow",
			Status: models.RunStatusCompleted, Trigger: models.TriggerManual, Tags: []string{"fixture"},
			StartedAt: stamp.Add(2 * time.Hour), CreatedAt: stamp.Add(2 * time.Hour)},
		&models.StateRun{RunID: "run-a", NodeID: "result", NodeType: models.NodeTypeOutput, Iteration: 1,
			Status: models.NodeRunStatusCompleted, OutputMd: "Earlier result", Outputs: map[string]any{"text": "earlier"}, StartedAt: &stamp},
		&models.StateRun{RunID: "run-a", NodeID: "result", NodeType: models.NodeTypeOutput, Iteration: 2,
			Status: models.NodeRunStatusCompleted, OutputMd: "Latest result", Outputs: map[string]any{"text": "latest"}, StartedAt: &latest},
		&models.RunVariable{RunID: "run-a", Name: "topic", Type: models.RunVariableTypeString, Value: "example"},
	)
	c := newM4HTTPContract(t, hn)
	const runs = "/api/runs"
	const filtered = runs + "?wf=m4-workflow&status=completed,failed&tag=fixture&pageSize=1"
	const run = runs + "/run-a"
	c.request("list_filtered_page_one", http.MethodGet, filtered+"&page=1", nil, http.StatusOK)
	c.request("list_filtered_page_two", http.MethodGet, filtered+"&page=2", nil, http.StatusOK)
	c.request("list_filtered_empty_page", http.MethodGet, filtered+"&page=3", nil, http.StatusOK)
	before := chatsession.CurrentSessionGeneration()
	detail, ok := c.request("get_iterations", http.MethodGet, run, nil, http.StatusOK).(map[string]any)
	if !ok {
		t.Fatal("run detail is not a JSON object")
	}
	raw, ok := detail["reviewSessionGeneration"].(json.Number)
	generation, err := strconv.ParseUint(string(raw), 10, 64)
	after := chatsession.CurrentSessionGeneration()
	if !ok || err != nil || generation < before || generation > after {
		t.Fatalf("review session generation = %#v, watermark during request [%d, %d]", detail["reviewSessionGeneration"], before, after)
	}
	// Earlier requests can advance the process-wide watermark.
	detail["reviewSessionGeneration"] = json.Number("0")
	c.request("get_missing", http.MethodGet, runs+"/missing", nil, http.StatusNotFound)
	c.request("variables", http.MethodGet, run+"/variables", nil, http.StatusOK)
	c.request("title_required", http.MethodPatch, run+"/title", map[string]string{"title": "   "}, http.StatusBadRequest)
	c.request("priority_terminal", http.MethodPatch, run+"/priority", map[string]string{"priority": "low"}, http.StatusBadRequest)
	c.request("title_update", http.MethodPatch, run+"/title", map[string]string{"title": "  Revised title  "}, http.StatusOK)
	var saved models.Run
	if err := hn.db.First(&saved, "id = ?", "run-a").Error; err != nil || saved.Title != "Revised title" || saved.Status != models.RunStatusCompleted {
		t.Fatalf("persisted run title=%q status=%q error=%v", saved.Title, saved.Status, err)
	}
	c.request("delete_terminal", http.MethodDelete, run, nil, http.StatusOK)
	c.request("get_deleted", http.MethodGet, run, nil, http.StatusNotFound)
	c.assertGolden("run_m4_http_contract.json")
}
