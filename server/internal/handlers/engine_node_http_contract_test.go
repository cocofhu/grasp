package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
)

func TestEngineNodeDialogueHTTPContract(t *testing.T) {
	hn := newHarness(t)
	seedDialogueRun(hn, "engine-dialogue")
	wire := newM4HTTPContract(t, hn)
	const path = "/api/runs/engine-dialogue/nodes/react/dialogue"
	anonymous := httptest.NewRecorder()
	hn.r.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, path, nil))
	wire.record("anonymous", anonymous, http.StatusUnauthorized)
	body := engineNodeContractFields(t, wire.request("full_snapshot", http.MethodGet, path, nil, http.StatusOK))
	epoch, ok := body["epoch"].(json.Number)
	if !ok {
		t.Fatalf("epoch = %#v, want a JSON integer", body["epoch"])
	}
	if value, err := epoch.Int64(); err != nil || value <= 0 {
		t.Fatalf("epoch = %s, want a positive integer", epoch)
	}
	body["epoch"] = json.Number("1")
	sequence, ok := body["seq"].(json.Number)
	if !ok {
		t.Fatalf("seq = %#v, want a JSON integer", body["seq"])
	}
	if value, err := sequence.Int64(); err != nil || value <= 0 {
		t.Fatalf("seq = %s, want a positive integer", sequence)
	}
	rows, ok := body["rows"].([]any)
	if !ok {
		t.Fatalf("rows = %#v, want a JSON array", body["rows"])
	}
	for _, row := range rows {
		fields := engineNodeContractFields(t, row)
		if fields["rev"] != sequence {
			t.Fatalf("row %v rev = %v, want snapshot sequence %s", fields["id"], fields["rev"], sequence)
		}
		fields["rev"] = json.Number("1")
	}
	body["seq"] = json.Number("1")
	wire.request("missing_run", http.MethodGet, "/api/runs/missing/nodes/react/dialogue", nil, http.StatusNotFound)
	wire.request("missing_dialogue", http.MethodGet, "/api/runs/engine-dialogue/nodes/missing/dialogue", nil, http.StatusNotFound)
	wire.assertGolden("engine_node_dialogue_http_contract.json")
}

func TestEngineNodeTakeoverHTTPContract(t *testing.T) {
	hn := newHarness(t)
	wire := newM4HTTPContract(t, hn)
	graph := takeoverHandlerGraph()
	seedM4HTTPRows(t, hn,
		&models.Run{ID: "engine-auto", WorkflowID: "wf", Status: models.RunStatusRunning, Graph: graph},
		&models.StateRun{RunID: "engine-auto", NodeID: "impl", NodeType: models.NodeTypeAgent, Iteration: 2, Status: models.NodeRunStatusRunning},
		&models.Run{ID: "engine-done", WorkflowID: "wf", Status: models.RunStatusCompleted, Graph: graph},
		&models.Run{ID: "engine-manual", WorkflowID: "wf", Status: models.RunStatusWaitingHuman, Graph: graph},
		&models.StateRun{RunID: "engine-manual", NodeID: "impl", NodeType: models.NodeTypeAgent, Iteration: 1, Status: models.NodeRunStatusWaitingHuman, Mode: models.NodeModeManual},
	)
	for _, test := range []struct {
		name, run, node string
		body            any
		status          int
	}{
		{"missing_run", "missing", "impl", nil, http.StatusNotFound},
		{"missing_node", "engine-auto", "missing", nil, http.StatusNotFound},
		{"not_auto", "engine-auto", "gate", nil, http.StatusConflict},
		{"run_ended", "engine-done", "impl", nil, http.StatusConflict},
		{"stale_iteration", "engine-auto", "impl", map[string]any{"iteration": 1}, http.StatusConflict},
		{"node_finishing", "engine-auto", "impl", nil, http.StatusConflict},
		{"already_manual", "engine-manual", "impl", nil, http.StatusOK},
		{"negative_iteration", "engine-auto", "impl", map[string]any{"iteration": -1}, http.StatusBadRequest},
		{"invalid_body", "engine-auto", "impl", map[string]any{"iteration": "wrong"}, http.StatusBadRequest},
	} {
		wire.request(test.name, http.MethodPost, "/api/runs/"+test.run+"/nodes/"+test.node+"/takeover", test.body, test.status)
	}
	wire.assertGolden("engine_node_takeover_http_contract.json")
}

type engineNodeContractProvider struct {
	laneProvider
	release chan struct{}
}

func (p *engineNodeContractProvider) ReactReply(ctx context.Context, _ runtime.NodeReq, _ []models.ReactMessage, _ string, _ []models.PromptImage, _ bool) runtime.ReactTurn {
	select {
	case <-ctx.Done():
	case <-p.release:
	}
	return runtime.ReactTurn{Interrupted: true, Msg: "Stopped"}
}

func (p *engineNodeContractProvider) ReviseInPlace(ctx context.Context, req runtime.NodeReq, history []models.ReactMessage, text string, images []models.PromptImage) runtime.ReactTurn {
	return p.ReactReply(ctx, req, history, text, images, false)
}

func TestEngineNodeTurnHTTPContract(t *testing.T) {
	provider := &engineNodeContractProvider{release: make(chan struct{})}
	hn := newHarness(t, provider)
	t.Cleanup(func() {
		close(provider.release)
		waitEngineNodeContractReady(t, hn, "engine-clarify", "react")
		waitEngineNodeContractReady(t, hn, "engine-gate", "producer")
	})
	wire := newM4HTTPContract(t, hn)
	seedDialogueRun(hn, "engine-clarify")
	seedDialogueRun(hn, "engine-closed")
	if err := hn.db.Model(&models.StateRun{}).Where("run_id = ?", "engine-closed").Update("status", models.NodeRunStatusCancelled).Error; err != nil {
		t.Fatal(err)
	}
	gateGraph := models.Graph{Nodes: []models.Node{
		{ID: "producer", Type: models.NodeTypeAgent, Caps: testPreviewCaps},
		{ID: "gate", Type: models.NodeTypeHumanGate, Config: map[string]any{"body_template": "{{nodes.producer.outputs.page}}"}},
		{ID: "unbound", Type: models.NodeTypeHumanGate},
	}, Edges: []models.Edge{{ID: "producer-gate", Source: "producer", Target: "gate"}}}
	seedM4HTTPRows(t, hn,
		&models.Run{ID: "engine-gate", WorkflowID: "wf", Status: models.RunStatusWaitingHuman, Graph: gateGraph},
		&models.StateRun{RunID: "engine-gate", NodeID: "producer", NodeType: models.NodeTypeAgent, Iteration: 1, Status: models.NodeRunStatusCompleted},
		&models.StateRun{RunID: "engine-gate", NodeID: "gate", NodeType: models.NodeTypeHumanGate, Iteration: 1, Status: models.NodeRunStatusWaitingHuman},
		&models.Gate{RunID: "engine-gate", NodeID: "gate", Iteration: 1, Title: "Review", RequestedAt: time.Date(2026, 1, 5, 4, 3, 2, 0, time.UTC)},
		&models.ReactConversation{RunID: "engine-gate", NodeID: "producer", Iteration: 1, Messages: []models.ReactMessage{{Role: models.ReactMessageRoleAgent, Text: "Ready for review"}}},
	)

	const clarify = "/api/runs/engine-clarify/nodes/react"
	const gate = "/api/runs/engine-gate/nodes/gate"
	wire.request("invalid_body", http.MethodPost, clarify+"/reply", nil, http.StatusBadRequest)
	wire.request("invalid_client_message", http.MethodPost, clarify+"/reply", map[string]any{"text": "Please continue", "clientMessageId": "bad"}, http.StatusBadRequest)
	wire.request("retry_with_force", http.MethodPost, clarify+"/reply", map[string]any{"retryLast": true, "force": true}, http.StatusBadRequest)
	wire.request("retry_with_references", http.MethodPost, clarify+"/reply", map[string]any{"retryLast": true, "references": []map[string]string{{"kind": "artifact", "target": "notes"}}}, http.StatusBadRequest)
	wire.request("ended_visit", http.MethodPost, "/api/runs/engine-closed/nodes/react/reply", map[string]any{
		"text":            "Keep this for the next turn",
		"clientMessageId": "5c9d1e7a-2f4b-4a6c-8e3d-1b7f9a2c6e54",
		"images":          []models.PromptImage{{Data: "QUJD", MimeType: "image/png", Name: "sample.png"}},
	}, http.StatusConflict)
	wire.request("empty_gate_reply", http.MethodPost, gate+"/reply", map[string]any{"text": " "}, http.StatusBadRequest)
	wire.request("gate_without_upstream", http.MethodPost, "/api/runs/engine-gate/nodes/unbound/cancel", nil, http.StatusBadRequest)

	for _, entry := range []struct{ name, path string }{{"clarify", clarify}, {"gate", gate}} {
		body := engineNodeContractFields(t, wire.request(entry.name+"_reply_accepted", http.MethodPost, entry.path+"/reply", map[string]any{"text": "Please revise the opening"}, http.StatusOK))
		waiting, ok := body["waiting"].(json.Number)
		if !ok {
			t.Fatalf("%s waiting = %#v, want a JSON integer", entry.name, body["waiting"])
		}
		if value, err := waiting.Int64(); err != nil || value < 0 || value > 1 {
			t.Fatalf("%s waiting = %s before its only turn starts, want 0 or 1", entry.name, waiting)
		}
		body["waiting"] = json.Number("0")
		wire.request(entry.name+"_cancel", http.MethodPost, entry.path+"/cancel", nil, http.StatusOK)
	}
	wire.assertGolden("engine_node_turn_http_contract.json")
}

func TestEngineNodeLiveReplyHTTPContract(t *testing.T) {
	provider := &chatLiveProvider{calls: make(chan chatLiveCall, 1)}
	hn := newHarness(t, provider)
	provider.eng = hn.engine()
	const run, node = "engine-live", "preview"
	t.Cleanup(func() { waitEngineNodeContractReady(t, hn, run, node) })
	seedInboxReview(t, hn, run, node, true)
	seedDirectPreview(t, hn, run, node)
	wire := newM4HTTPContract(t, hn)
	request := map[string]any{"live": models.LiveEvent{
		Op: models.LiveOpGenerate, SID: "chat01", Scope: models.LiveScopePage, Prompt: "Make three variants", Count: 3,
	}}
	response := engineNodeContractFields(t, wire.request("live_accepted", http.MethodPost, "/api/runs/"+run+"/nodes/"+node+"/reply", request, http.StatusOK))
	live := engineNodeContractFields(t, response["live"])
	for _, field := range []string{"createdAt", "updatedAt"} {
		value, ok := live[field].(string)
		when, err := time.Parse(time.RFC3339Nano, value)
		if !ok || err != nil || when.IsZero() {
			t.Fatalf("%s = %#v, want an initialized timestamp", field, live[field])
		}
		live[field] = "2026-01-05T04:03:02Z"
	}
	select {
	case call := <-provider.calls:
		if call.err != nil {
			t.Fatal(call.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the existing Live turn did not reach the provider")
	}
	wire.assertGolden("engine_node_live_reply_http_contract.json")
}

func waitEngineNodeContractReady(t *testing.T, hn *harness, run, node string) {
	t.Helper()
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	poll := time.NewTicker(time.Millisecond)
	defer poll.Stop()
	for !hn.h.Eng.ReviewSessionReady(run, node) {
		select {
		case <-poll.C:
		case <-timeout.C:
			t.Errorf("node %s/%s did not settle before test cleanup", run, node)
			return
		}
	}
}

func engineNodeContractFields(t *testing.T, body any) map[string]any {
	t.Helper()
	fields, ok := body.(map[string]any)
	if !ok {
		t.Fatalf("response = %#v, want a JSON object", body)
	}
	return fields
}
