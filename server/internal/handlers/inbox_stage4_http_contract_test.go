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

func TestInboxStage4HTTPContract(t *testing.T) {
	hn := newHarness(t)
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	gateGraph := models.Graph{Nodes: []models.Node{
		{ID: "producer", Type: "agent", Label: "Producer"},
		{ID: "approval", Type: "human_gate", Label: "Approval", Config: map[string]any{"body_template": "{{nodes.producer.outputs.result}}"}},
	}}
	clarifyGraph := models.Graph{Nodes: []models.Node{{ID: "question", Type: "agent", Label: "Question", Caps: testClarifyCaps}}}
	seedM4HTTPRows(t, hn,
		&models.Run{ID: "inbox-gate", WorkflowID: "inbox-workflow", WorkflowName: "Approval Flow", Title: " Gate title ", Tags: []string{"group"}, Status: models.RunStatusWaitingHuman, StartedAt: base, Graph: gateGraph},
		&models.Gate{RunID: "inbox-gate", NodeID: "approval", Iteration: 2, WorkflowID: "inbox-workflow", WorkflowName: "Approval Flow", Title: "Approve", BodyMd: "Review the result", RequestedAt: base.Add(time.Minute)},
		&models.StateRun{RunID: "inbox-gate", NodeID: "producer", Iteration: 1, Status: models.NodeRunStatusCompleted},
		&models.StateRun{RunID: "inbox-gate", NodeID: "producer", Iteration: 2, Status: models.NodeRunStatusCompleted, Outputs: map[string]any{"result": "written"}},
		&models.StateRun{RunID: "inbox-gate", NodeID: "approval", Iteration: 2, Status: models.NodeRunStatusWaitingHuman},
		&models.Run{ID: "inbox-clarify", WorkflowID: "inbox-workflow", WorkflowName: "Approval Flow", Status: models.RunStatusWaitingHuman, StartedAt: base, Graph: clarifyGraph},
		&models.ReactConversation{RunID: "inbox-clarify", NodeID: "question", Iteration: 1, Messages: []models.ReactMessage{{Role: "agent", Text: "Which target?", At: base.Add(2 * time.Minute).Format(time.RFC3339)}}},
		&models.StateRun{RunID: "inbox-clarify", NodeID: "question", Iteration: 1, Status: models.NodeRunStatusWaitingHuman},
	)
	wire := newM4HTTPContract(t, hn)
	wire.request("newest_page", http.MethodGet, "/api/pending-nodes?page=1&pageSize=1", nil, http.StatusOK)
	wire.request("older_page", http.MethodGet, "/api/pending-nodes?page=2&pageSize=1", nil, http.StatusOK)
	wire.request("beyond_end", http.MethodGet, "/api/pending-nodes?page=3&pageSize=1", nil, http.StatusOK)
	wire.request("tag_with_workflow", http.MethodGet, "/api/pending-nodes?wf=inbox-workflow&tag=group", nil, http.StatusOK)
	wire.request("invalid_page", http.MethodGet, "/api/pending-nodes?page=0", nil, http.StatusBadRequest)
	contextSnapshot := func(name, path string) map[string]any {
		before := chatsession.CurrentSessionGeneration()
		detail := inboxContractObject(t, wire.request(name, http.MethodGet, path, nil, http.StatusOK))
		raw, ok := detail["reviewSessionGeneration"].(json.Number)
		generation, err := strconv.ParseUint(string(raw), 10, 64)
		after := chatsession.CurrentSessionGeneration()
		if !ok || err != nil || generation < before || generation > after {
			t.Fatalf("%s review session generation = %#v, want [%d, %d]", name, detail["reviewSessionGeneration"], before, after)
		}
		detail["reviewSessionGeneration"] = json.Number("0")
		return detail
	}
	contextSnapshot("gate_context", "/api/runs/inbox-gate/nodes/approval/context?iteration=2")
	detail := contextSnapshot("clarify_context", "/api/runs/inbox-clarify/nodes/question/context?iteration=1")
	dialogues := inboxContractObject(t, detail["dialogueByNode"])
	dialogue := inboxContractObject(t, dialogues["question"])
	rows, ok := dialogue["rows"].([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("expected one seeded dialogue row, got %#v", dialogue["rows"])
	}
	row := inboxContractObject(t, rows[0])
	rev := inboxContractVersion(t, row, "rev")
	if seq := inboxContractVersion(t, dialogue, "seq"); rev > seq {
		t.Fatalf("dialogue row revision %d exceeds sequence %d", rev, seq)
	}
	inboxContractVersion(t, dialogue, "epoch")
	wire.request("no_longer_pending", http.MethodGet, "/api/runs/inbox-gate/nodes/approval/context?iteration=1", nil, http.StatusOK)
	wire.request("missing_run", http.MethodGet, "/api/runs/missing/nodes/approval/context?iteration=2", nil, http.StatusNotFound)
	wire.assertGolden("inbox_stage4_http_contract.json")
}

func inboxContractObject(t *testing.T, value any) map[string]any {
	t.Helper()
	fields, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object, got %#v", value)
	}
	return fields
}

func inboxContractVersion(t *testing.T, object map[string]any, name string) int64 {
	t.Helper()
	raw, ok := object[name].(json.Number)
	if !ok {
		t.Fatalf("expected numeric %s, got %#v", name, object[name])
	}
	value, err := raw.Int64()
	if err != nil || value <= 0 {
		t.Fatalf("expected positive integer %s, got %s", name, raw)
	}
	// Starts and previous tests can advance the engine's version counters.
	object[name] = json.Number("1")
	return value
}
