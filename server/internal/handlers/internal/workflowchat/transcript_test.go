package workflowchat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestTranscriptSeparatesVisitsAndGeneratedTurns(t *testing.T) {
	run := models.Run{
		ID: "r", SessionID: "chat", ExecutionVersion: models.RunExecutionSession,
		SessionFlow: &models.RunSessionFlow{Owner: "owner", VisitID: 41, NodeID: "implement",
			Turns: []models.RunSessionTurn{
				{Kind: models.RunSessionTurnAutomatic, RequestID: "pending", Instruction: "private data"},
				{Kind: models.RunSessionTurnReply, TurnID: "typed", Input: &models.CompositeText{Text: "private data"}},
			}},
	}
	load := func(ctx context.Context, runID, sessionID string) ([]models.WorkflowTurnScope, error) {
		if runID != "r" || sessionID != "chat" {
			t.Fatal("wrong transcript")
		}
		scope := func(visit uint, node, request string) models.WorkflowTurnScope {
			return models.WorkflowTurnScope{RunID: "r", NodeID: node, StateRunID: visit, TurnID: models.WorkflowDeliveryID("r", request)}
		}
		return []models.WorkflowTurnScope{
			scope(38, "clarify", "visit-38-opening"),
			scope(38, "clarify", "visit-38-user-confirm-1"),
			scope(38, "clarify", "visit-38-followup-2"),
			scope(39, "implement", "visit-39-automatic"),
			{RunID: "other", TurnID: "excluded"},
		}, nil
	}
	out := make(map[string]any)
	AddSession(t.Context(), out, run, "reader", false, load)
	summary := out["workflowSession"].(SessionSummary)
	data, err := json.Marshal(summary)
	if err != nil || strings.Contains(string(data), "private data") || summary.CanWrite || summary.ConfirmNodeID != "" {
		t.Fatalf("unexpected member projection: %s %v", data, err)
	}
	view := summary.Transcript
	if view == nil || view.VisitID != 41 || view.NodeID != "implement" || len(view.Turns) != 6 || view.Turns["typed"].Control {
		t.Fatalf("transcript: %+v", view)
	}
	for _, tc := range []struct {
		req     string
		visit   uint
		control bool
	}{
		{"visit-38-opening", 38, false}, {"visit-38-user-confirm-1", 38, true}, {"visit-38-followup-2", 38, true},
		{"visit-39-automatic", 39, true}, {"pending", 41, true},
	} {
		got := view.Turns[models.WorkflowDeliveryID("r", tc.req)]
		if got.VisitID != tc.visit || got.Control != tc.control {
			t.Errorf("%s: %+v", tc.req, got)
		}
	}
	AddSession(t.Context(), out, run, "owner", false, nil)
	list := out["workflowSession"].(SessionSummary)
	if !list.CanWrite || list.Transcript != nil {
		t.Fatal("list must not query or embed dialogue")
	}
}

func TestPendingReplyIDs(t *testing.T) {
	access := Access{Run: models.Run{ID: "r", Status: models.RunStatusQueued, SessionFlow: &models.RunSessionFlow{
		Turns: []models.RunSessionTurn{
			{Kind: models.RunSessionTurnAutomatic, RequestID: "private"},
			{Kind: models.RunSessionTurnReply, RequestID: "awaiting"},
			{Kind: models.RunSessionTurnReply, RequestID: "done", Settled: true},
			{Kind: models.RunSessionTurnReply, RequestID: "failed", Failure: "invalid"},
			{Kind: models.RunSessionTurnReply, RequestID: "accepted", TurnID: "dispatched"},
		},
	}}}
	if access.PendingReplyIDs() != nil {
		t.Fatal("read-only session received outbox metadata")
	}
	access.CanWrite = true
	if ids := access.PendingReplyIDs(); len(ids) != 1 || ids[0] != models.WorkflowDeliveryID("r", "awaiting") {
		t.Fatalf("pending: %v", ids)
	}
	access.Run.Status = models.RunStatusCancelled
	if ids := access.PendingReplyIDs(); ids == nil || len(ids) != 0 {
		t.Fatalf("terminal session should confirm an empty outbox, got %#v", ids)
	}
}
