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
			if _, known := flow.ControlTurns[scope.StateRunID]; !known && scope.StateRunID != flow.VisitID {
				counts[scope.StateRunID]++
			}
		}
	}
	for visit, ids := range flow.ControlTurns {
		for _, id := range ids {
			view.markControl(visit, id)
		}
	}
	view.legacyControls(run.ID, counts)
	// Prefer the exact kind while the outbox exists, including a turn whose
	// submission has been dispatched but has not yet been acknowledged.
	for _, turn := range flow.Turns {
		if turn.Failure == "" {
			view.Turns[turn.DeliveryID(run.ID)] = Turn{NodeID: flow.NodeID, VisitID: flow.VisitID, Control: turn.IsControl()}
		}
	}
	return view
}

// Only visits archived before source tracking need the old best-effort lookup.
// A receipt has no copy of the original request key or input after settlement.
func (v *Transcript) legacyControls(runID string, counts map[uint]int) {
	for visit, count := range counts {
		mark := func(request string) { v.markControl(visit, models.WorkflowDeliveryID(runID, request)) }
		mark(models.WorkflowInitialRequest(visit, models.RunSessionTurnAutomatic))
		for i := range count {
			mark(models.WorkflowReplyRequest(visit, models.WorkflowConfirmKey(i)))
			mark(models.WorkflowFollowupRequest(visit, i))
		}
	}
}

func (v *Transcript) markControl(visit uint, id string) {
	if t, ok := v.Turns[id]; ok && t.VisitID == visit {
		t.Control = true
		v.Turns[id] = t
	}
}
