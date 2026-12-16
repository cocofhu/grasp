package workflowchat

import (
	"github.com/cocofhu/grasp/internal/models"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

// SessionSummary is the run view's link to the session and current interaction.
type SessionSummary struct {
	Transcript    *Transcript `json:"transcript,omitempty"`
	ID            string      `json:"id,omitempty"`
	CanWrite      bool        `json:"canWrite"`
	ConfirmNodeID string      `json:"confirmNodeId,omitempty"`
}

func Summary(run models.Run, canWrite bool) SessionSummary {
	view := SessionSummary{ID: run.SessionID, CanWrite: canWrite}
	flow := run.SessionFlow
	if !canWrite || view.ID == "" || run.Status.IsTerminal() || flow == nil || !flow.AgentReady {
		return view
	}
	for _, turn := range flow.Turns {
		if turn.Kind == models.RunSessionTurnConfirm && !turn.Settled {
			return view
		}
	}
	if node := run.Graph.FindNode(flow.NodeID); node != nil && node.Caps.Clarify() {
		view.ConfirmNodeID = node.ID
	}
	return view
}

// PendingReplyIDs distinguishes an empty workflow outbox from an unknown one.
// Only the delivery IDs of replies awaiting dispatch may leave the run.
func (a Access) PendingReplyIDs() []string {
	flow := a.Run.SessionFlow
	if !a.CanWrite || flow == nil {
		return nil
	}
	ids := []string{}
	if a.Run.Status.IsTerminal() {
		return ids
	}
	for _, turn := range flow.Turns {
		if turn.Kind == models.RunSessionTurnReply && turn.TurnID == "" && !turn.Settled && turn.Failure == "" {
			ids = append(ids, turn.DeliveryID(a.Run.ID))
		}
	}
	return ids
}

// AddReplyStates keeps the legacy outbox list for writers. The run snapshot
// precedes the receipt lookup, so a persisted receipt takes precedence.
func (a Access) AddReplyStates(view *soloapi.SessionView) {
	view.WorkflowPendingIDs = a.PendingReplyIDs()
	for _, id := range view.WorkflowPendingIDs {
		if view.TurnStates[id] == soloapi.TurnAbsent {
			view.TurnStates[id] = soloapi.TurnPending
		}
	}
}
