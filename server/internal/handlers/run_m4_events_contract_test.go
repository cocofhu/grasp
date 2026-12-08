package handlers_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

func TestM4RunEventReadContracts(t *testing.T) {
	hn := newHarness(t)
	stamp := time.Date(2025, time.January, 2, 12, 0, 0, 0, time.UTC)
	repeat := stamp.Add(time.Minute)
	graph := models.Graph{Nodes: []models.Node{
		{ID: "input", Type: models.NodeTypeInput, Label: "Input"},
		{ID: "output", Type: models.NodeTypeOutput, Label: "Output"},
	}}
	seedM4HTTPRows(t, hn,
		&models.Run{ID: "m4-reads", WorkflowName: "Recorded run", Status: models.RunStatusCompleted, Graph: graph, StartedAt: stamp},
		&models.StateRun{RunID: "m4-reads", NodeID: "input", NodeType: models.NodeTypeInput,
			Iteration: 1, Status: models.NodeRunStatusCompleted, OutputMd: "input was recorded", StartedAt: &stamp,
			Events: []models.AcpEvent{{T: 1, Kind: "message", Text: "first"}}},
		&models.StateRun{RunID: "m4-reads", NodeID: "input", NodeType: models.NodeTypeInput,
			Iteration: 2, Status: models.NodeRunStatusCompleted, OutputMd: "retry was recorded", StartedAt: &repeat,
			Events: []models.AcpEvent{{T: 2, Kind: "message", Text: "second"}, {T: 3, Kind: "message", Text: "third"}}},
		&models.SandboxLog{Name: "archived-container", RunID: "m4-reads", NodeID: "input", Content: "background log\n"},
	)
	contract := newM4HTTPContract(t, hn)
	const run = "/api/runs/m4-reads"
	contract.request("chain_full", http.MethodGet, run+"/conversation-chain", nil, http.StatusOK)
	contract.request("chain_first_visit", http.MethodGet, run+"/conversation-chain?until=input&iteration=1", nil, http.StatusOK)
	contract.request("chain_iteration_requires_until", http.MethodGet, run+"/conversation-chain?iteration=1", nil, http.StatusBadRequest)
	contract.request("chain_bad_iteration", http.MethodGet, run+"/conversation-chain?until=input&iteration=bad", nil, http.StatusBadRequest)
	contract.request("chain_unknown_visit", http.MethodGet, run+"/conversation-chain?until=missing", nil, http.StatusBadRequest)
	contract.request("chain_missing_run", http.MethodGet, "/api/runs/missing/conversation-chain?iteration=bad", nil, http.StatusNotFound)
	contract.request("transcript", http.MethodGet, run+"/llm-transcript", nil, http.StatusOK)
	contract.request("transcript_missing", http.MethodGet, "/api/runs/missing/llm-transcript", nil, http.StatusNotFound)
	contract.request("variables_unknown_run", http.MethodGet, "/api/runs/missing/variables", nil, http.StatusOK)
	contract.request("node_events", http.MethodGet, run+"/nodes/input/events", nil, http.StatusOK)
	page := contract.request("node_events_page", http.MethodGet, run+"/nodes/input/events?limit=1", nil, http.StatusOK).(map[string]any)
	cursor, ok := page["nextCursor"].(string)
	if !ok || cursor == "" {
		t.Fatalf("stored events did not return a next page cursor: %#v", page)
	}
	contract.request("node_events_next_page", http.MethodGet, run+"/nodes/input/events?limit=1&cursor="+cursor, nil, http.StatusOK)
	contract.request("node_events_bad_limit", http.MethodGet, run+"/nodes/input/events?limit=101", nil, http.StatusBadRequest)
	contract.request("node_events_empty", http.MethodGet, run+"/nodes/unknown/events?limit=1", nil, http.StatusOK)
	contract.request("logs_missing_run", http.MethodGet, "/api/runs/missing/logs/export", nil, http.StatusNotFound)
	logs := hn.do(http.MethodGet, run+"/logs/export", nil)
	header := logs.Header()
	if logs.Code != http.StatusOK || header.Get("Content-Type") != "text/plain; charset=utf-8" ||
		header.Get("Content-Disposition") != "attachment; filename=\"m4-reads-logs.txt\"" {
		t.Fatalf("log download = %d, %v", logs.Code, header)
	}
	first, second, tail := strings.Index(logs.Body.String(), "input was recorded"),
		strings.Index(logs.Body.String(), "retry was recorded"), strings.Index(logs.Body.String(), "background log")
	if first < 0 || second < 0 || tail < 0 || first >= second || strings.Count(logs.Body.String(), "background log") != 1 {
		t.Fatalf("log export lost original order or de-duplication:\n%s", logs.Body.String())
	}
	upgrade := hn.do(http.MethodGet, run+"/events", nil)
	if upgrade.Code != http.StatusBadRequest || upgrade.Header().Get("Sec-Websocket-Version") != "13" {
		t.Fatalf("WebSocket response without upgrade = %d, %v", upgrade.Code, upgrade.Header())
	}
	contract.assertGolden("run_m4_event_reads_contract.json")
}
