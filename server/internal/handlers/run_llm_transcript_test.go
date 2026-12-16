package handlers_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestRunLlmTranscriptOrdersByStartAndReturnsFullPrompts(t *testing.T) {
	h := newHarness(t)
	long := strings.Repeat("问", 400)
	t0 := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	t1 := t0.Add(5 * time.Second)
	h.db.Create(&models.Run{ID: "run-tr", Status: "running", StartedAt: t0})
	// n2 iteration 1 sorts first by iteration but started later than n1 iteration 2.
	h.db.Create(&models.StateRun{RunID: "run-tr", NodeID: "n2", Iteration: 1, Status: "running", StartedAt: &t1})
	h.db.Create(&models.StateRun{RunID: "run-tr", NodeID: "n1", Iteration: 2, Status: "completed", StartedAt: &t0,
		Usage:  &models.TokenUsage{InputTokens: 10, OutputTokens: 2},
		Events: []models.AcpEvent{{Kind: models.AcpKindPrompt, Text: long}, {Kind: "message", Text: "ok"}, {Kind: models.AcpKindTurnEnd}}})

	w := h.do(http.MethodGet, "/api/runs/run-tr/llm-transcript", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Executions []struct {
			NodeID string             `json:"nodeId"`
			Events []models.AcpEvent  `json:"events"`
			Usage  *models.TokenUsage `json:"usage"`
		} `json:"executions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Executions) != 2 || body.Executions[0].NodeID != "n1" || body.Executions[1].NodeID != "n2" {
		t.Fatalf("want chronological n1,n2; got %+v", body.Executions)
	}
	if got := body.Executions[0].Events[0].Text; got != long {
		t.Fatalf("transcript must return the full prompt, got %d runes", len([]rune(got)))
	}
	if body.Executions[0].Usage == nil || body.Executions[0].Usage.InputTokens != 10 {
		t.Fatalf("usage missing: %+v", body.Executions[0].Usage)
	}
	// Run detail and node events only carry a preview.
	for _, path := range []string{"/api/runs/run-tr", "/api/runs/run-tr/nodes/n1/events"} {
		w = h.do(http.MethodGet, path, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s status %d", path, w.Code)
		}
		if strings.Contains(w.Body.String(), long) {
			t.Fatalf("%s leaked the full prompt", path)
		}
		if !strings.Contains(w.Body.String(), `"truncated":true`) {
			t.Fatalf("%s missing truncated flag", path)
		}
	}
}

func TestRunLlmTranscriptNotFound(t *testing.T) {
	h := newHarness(t)
	if w := h.do(http.MethodGet, "/api/runs/nope/llm-transcript", nil); w.Code != http.StatusNotFound {
		t.Fatalf("status %d", w.Code)
	}
}

func TestRunLlmTranscriptScopesPublicWorkflowMessages(t *testing.T) {
	h := newHarness(t)
	solo := solosession.NewSoloService(h.db, h.sandboxService(), h.h.Agents, nil)
	h.h.Solo, h.h.WorkflowTranscript = solo, solo.WorkflowTranscript
	const id, session = "run-llm", "workflow-llm"
	first := models.StateRun{RunID: id, NodeID: "implement", Iteration: 1, Status: models.NodeRunStatusFailed}
	second := models.StateRun{RunID: id, NodeID: "implement", Iteration: 2, Status: models.NodeRunStatusCompleted}
	seedM4HTTPRows(t, h, &first, &second)
	run := models.Run{ID: id, Status: models.RunStatusCompleted, SessionID: session, ExecutionVersion: models.RunExecutionSession,
		SessionFlow: &models.RunSessionFlow{Owner: "admin", NodeID: "output", ControlTurns: map[uint][]string{second.ID: {"auto"}}}}
	seedM4HTTPRows(t, h, &run, &models.SoloSession{ID: session, RunID: &run.ID, UserID: "admin", Status: models.SoloStatusRunning})
	for key, state := range map[string]models.StateRun{"one": first, "two": first, "auto": second, "mismatch": {ID: second.ID, NodeID: "other", RunID: id}} {
		seedM4HTTPRows(t, h, &models.WorkflowTurn{ID: key, RunID: id, SessionID: session, NodeID: state.NodeID, StateRunID: state.ID, Status: models.WorkflowTurnSucceeded})
	}
	for i, msg := range []models.SoloMessage{
		{ID: "one", Role: "user", Content: "first"},
		{ID: "two", Role: "user", Content: "queued"},
		{ID: "reply:one", TurnID: "one", Role: "assistant", Content: "answer one", Status: "ok", Usage: &models.TokenUsage{InputTokens: 18}},
		{ID: "reply:two", TurnID: "two", Role: "assistant", Content: "answer two", Status: "failed", Error: "offline"},
		{ID: "auto", Role: "user", Content: "private-control"},
		{ID: "reply:auto", TurnID: "auto", Role: "assistant", Content: "fixed", Status: "ok", Events: []json.RawMessage{json.RawMessage(`{"prompt":"private-frame"}`)}},
		{ID: "unmapped", Role: "user", Content: "private-unmapped"},
		{ID: "mismatch", Role: "user", Content: "private-mismatch"},
		{ID: "system", TurnID: "auto", Role: "system", Content: "private-system"},
	} {
		msg.SessionID, msg.CreatedAt = session, time.Unix(1000+int64(i), 0)
		seedM4HTTPRows(t, h, &msg)
	}
	reader := workflowMemberCookie(t, h, "llmviewer", false)
	w := h.doWithCookie(http.MethodGet, "/api/runs/"+id+"/llm-transcript", nil, reader)
	var dto struct{ Executions []models.StateRun }
	if err := json.Unmarshal(w.Body.Bytes(), &dto); err != nil || w.Code != http.StatusOK || len(dto.Executions) != 2 || strings.Contains(w.Body.String(), "private-") {
		t.Fatalf("unexpected transcript response (%v): %s", err, w.Body.String())
	}
	a, b := dto.Executions[0].Events, dto.Executions[1].Events
	if len(a) != 6 || a[0].Kind != models.AcpKindPrompt || a[0].Text != "first" || a[1].Text != "answer one" ||
		a[2].Kind != models.AcpKindTurnEnd || a[2].Usage == nil || a[2].Usage.InputTokens != 18 || a[3].Text != "queued" ||
		a[4].Text != "answer two" || a[5].Status != models.ToolCallStatusFailed || a[5].Text != "offline" ||
		len(b) != 2 || b[0].Kind != models.AcpKindMessage || b[0].Text != "fixed" || b[1].At == "" {
		t.Fatalf("wrong turn grouping or usage: %s", w.Body.String())
	}
}
