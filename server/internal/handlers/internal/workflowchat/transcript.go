package workflowchat

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
)

type TranscriptReader func(context.Context, string, string) ([]models.WorkflowTurnScope, error)

// Transcript contains presentation metadata only. A member reading a run must
// never receive the stored user input, tool permissions or private instruction.
type Transcript struct {
	AgentReady bool            `json:"agentReady"`
	NodeID     string          `json:"nodeId"`
	VisitID    uint            `json:"visitId"`
	Turns      map[string]Turn `json:"turns"`
}

type Turn struct {
	NodeID  string `json:"nodeId"`
	VisitID uint   `json:"visitId"`
	Control bool   `json:"control,omitempty"`
}

// AddSession keeps the list lightweight. Only detail views request a transcript.
func AddSession(ctx context.Context, out map[string]any, run models.Run, actor string, admin bool, read TranscriptReader) {
	flow := run.SessionFlow
	if run.ExecutionVersion != models.RunExecutionSession || flow == nil {
		return
	}
	view := Summary(run, admin || (actor != "" && actor == flow.Owner))
	if read != nil && run.SessionID != "" {
		if scopes, err := read(ctx, run.ID, run.SessionID); err == nil {
			view.Transcript = transcript(run, scopes)
		}
	}
	out["workflowSession"] = view
}

func transcript(run models.Run, scopes []models.WorkflowTurnScope) *Transcript {
	flow := run.SessionFlow
	view := &Transcript{AgentReady: flow.AgentReady, NodeID: flow.NodeID, VisitID: flow.VisitID, Turns: make(map[string]Turn, len(scopes))}
	counts := make(map[uint]int)
	for _, scope := range scopes {
		if scope.RunID == run.ID {
			view.Turns[scope.TurnID] = Turn{NodeID: scope.NodeID, VisitID: scope.StateRunID}
			counts[scope.StateRunID]++
		}
	}
	// Older visits retain only receipt ids. Match the stable idempotency keys,
	// never translated message text, position in the chat or an Agent reply.
	for visit, count := range counts {
		view.markControl(run.ID, models.WorkflowInitialRequest(visit, models.RunSessionTurnAutomatic))
		for i := range count {
			view.markControl(run.ID, models.WorkflowReplyRequest(visit, models.WorkflowConfirmKey(i)))
			view.markControl(run.ID, models.WorkflowFollowupRequest(visit, i))
		}
	}
	// Prefer the exact kind while the outbox exists, including a turn whose
	// submission has been dispatched but has not yet been acknowledged.
	for _, turn := range flow.Turns {
		id := turn.TurnID
		if id == "" {
			id = models.WorkflowDeliveryID(run.ID, turn.RequestID)
		}
		view.Turns[id] = Turn{NodeID: flow.NodeID, VisitID: flow.VisitID,
			Control: turn.Kind == models.RunSessionTurnAutomatic || turn.Kind == models.RunSessionTurnConfirm}
	}
	return view
}

func (v *Transcript) markControl(runID, request string) {
	id := models.WorkflowDeliveryID(runID, request)
	if t, ok := v.Turns[id]; ok {
		t.Control = true
		v.Turns[id] = t
	}
}
