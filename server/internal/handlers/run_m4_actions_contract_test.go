package handlers_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
)

func TestM4RunLaunchAndActions(t *testing.T) {
	hn := newHarness(t)
	if err := hn.h.WorkflowEdit.Save((*workflowapi.Definition)(&workflowtest.Definition{
		ID: "m4-run-workflow", Name: "Run contract",
		Graph: models.Graph{
			Nodes: []models.Node{{ID: "input", Type: models.NodeTypeInput}, {ID: "output", Type: models.NodeTypeOutput}},
			Edges: []models.Edge{{ID: "flow", Source: "input", Target: "output"}},
		},
	})); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2025, time.January, 2, 12, 0, 0, 0, time.UTC)
	graph := models.Graph{Nodes: []models.Node{
		{ID: "input", Type: models.NodeTypeInput},
		{ID: "approve", Type: models.NodeTypeHumanGate, Config: map[string]any{
			"actions": []any{map[string]any{"id": "approve", "label": "Approve"}},
		}},
	}}
	seedM4HTTPRows(t, hn,
		&models.Run{ID: "terminal", Status: models.RunStatusCompleted, Graph: graph, StartedAt: stamp},
		&models.Run{ID: "waiting", Status: models.RunStatusWaitingHuman, Graph: graph, StartedAt: stamp},
		&models.Run{ID: "priority", Status: models.RunStatusWaitingHuman, Graph: graph, StartedAt: stamp},
		&models.Run{ID: "cancel", Status: models.RunStatusWaitingHuman, Graph: graph, StartedAt: stamp},
		&models.Run{ID: "failed", Status: models.RunStatusFailed, Graph: graph, StartedAt: stamp},
		&models.StateRun{RunID: "waiting", NodeID: "input", Iteration: 1, Status: models.NodeRunStatusCompleted},
		&models.Gate{RunID: "waiting", NodeID: "approve", Iteration: 1, RequestedAt: stamp,
			Actions: []models.GateAction{{ID: "approve", Label: "Approve"}}},
	)
	contract := newM4HTTPContract(t, hn)
	const launch = "/api/workflows/m4-run-workflow/runs"
	contract.request("start_bad_json", http.MethodPost, launch, "invalid object", http.StatusBadRequest)
	contract.request("start_unknown_trigger", http.MethodPost, launch, map[string]string{"trigger": "fixture-unknown"}, http.StatusBadRequest)
	contract.request("start_unknown_workflow", http.MethodPost, "/api/workflows/missing/runs", nil, http.StatusBadRequest)
	contract.request("start_unpublished", http.MethodPost, launch, map[string]bool{"publishedSnapshot": true}, http.StatusBadRequest)
	start := contract.request("start_draft_with_title", http.MethodPost, launch, map[string]any{
		"title": "  launch title  ", "priority": "low", "tags": []string{"fixture", "fixture", "release"},
		"firstMessage": map[string]string{"text": "opening note"},
	}, http.StatusOK).(map[string]any)
	id, ok := start["id"].(string)
	if !ok || id == "" {
		t.Fatalf("start id = %#v", start["id"])
	}
	var started models.Run
	if err := hn.db.First(&started, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	if started.Title != "launch title" || started.Priority != models.PriorityLow ||
		strings.Join(started.Tags, ",") != "fixture,release" || started.FirstMessage == nil || started.FirstMessage.Text != "opening note" {
		t.Fatalf("persisted launch title=%q, priority=%d, tags=%v, first message=%#v",
			started.Title, started.Priority, started.Tags, started.FirstMessage)
	}
	start["id"] = "<persisted-run-id>"
	contract.request("cancel_missing", http.MethodPost, "/api/runs/missing/cancel", nil, http.StatusNotFound)
	contract.request("cancel_completed", http.MethodPost, "/api/runs/terminal/cancel", nil, http.StatusBadRequest)
	contract.request("cancel_waiting", http.MethodPost, "/api/runs/cancel/cancel", nil, http.StatusOK)
	contract.request("cancel_idempotent", http.MethodPost, "/api/runs/cancel/cancel", nil, http.StatusOK)
	var cancelled models.Run
	if err := hn.db.First(&cancelled, "id = ?", "cancel").Error; err != nil || cancelled.Status != models.RunStatusCancelled {
		t.Fatalf("cancel persisted %q: %v", cancelled.Status, err)
	}
	contract.request("active_delete", http.MethodDelete, "/api/runs/priority", nil, http.StatusConflict)
	contract.request("priority_update", http.MethodPatch, "/api/runs/priority/priority", map[string]string{"priority": "high"}, http.StatusOK)
	contract.request("keep_alive", http.MethodPut, "/api/runs/priority/keep-alive", map[string]bool{"keepAlive": true}, http.StatusOK)
	contract.request("keep_alive_invalid", http.MethodPut, "/api/runs/priority/keep-alive", map[string]string{"keepAlive": "on"}, http.StatusBadRequest)
	contract.request("resume_bad_json_before_missing", http.MethodPost, "/api/runs/missing/resume", "invalid object", http.StatusBadRequest)
	contract.request("resume_missing", http.MethodPost, "/api/runs/missing/resume", nil, http.StatusNotFound)
	contract.request("resume_no_history", http.MethodPost, "/api/runs/failed/resume", nil, http.StatusConflict)
	contract.request("resume_at_node", http.MethodPost, "/api/runs/failed/resume", map[string]string{"nodeId": "input"}, http.StatusOK)
	const gate = "/api/runs/waiting/nodes/approve/decision"
	contract.request("decision_bad_json", http.MethodPost, gate, "invalid object", http.StatusBadRequest)
	contract.request("decision_unknown_action", http.MethodPost, gate, map[string]string{"action": "unknown"}, http.StatusBadRequest)
	contract.request("decision_approve", http.MethodPost, gate, map[string]any{"action": "approve", "form": map[string]string{}}, http.StatusOK)
	contract.assertGolden("run_m4_actions_contract.json")
}
