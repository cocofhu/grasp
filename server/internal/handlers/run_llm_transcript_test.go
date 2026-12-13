package handlers_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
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
