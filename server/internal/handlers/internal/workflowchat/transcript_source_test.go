package workflowchat

import (
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestTranscriptUsesRecordedControlIDs(t *testing.T) {
	id := func(visit uint, index int) string {
		return models.WorkflowDeliveryID("r", models.WorkflowReplyRequest(visit, models.WorkflowConfirmKey(index)))
	}
	run := models.Run{ID: "r", SessionFlow: &models.RunSessionFlow{
		NodeID: "clarify", VisitID: 11,
		ControlTurns: map[uint][]string{7: {id(7, 1)}, 8: nil, 9: {"generated"}},
		Turns: []models.RunSessionTurn{
			{TurnID: "live", Kind: models.RunSessionTurnConfirm, UserConfirmation: true},
			{TurnID: "followup", Kind: models.RunSessionTurnConfirm},
			{RequestID: "rejected", Kind: models.RunSessionTurnReply, Failure: "rejected"},
		},
	}}
	scopes := []models.WorkflowTurnScope{
		{RunID: "r", NodeID: "clarify", StateRunID: 7, TurnID: id(7, 1)},
		{RunID: "r", NodeID: "clarify", StateRunID: 8, TurnID: id(8, 0)},
		{RunID: "r", NodeID: "clarify", StateRunID: 9, TurnID: "generated"},
		{RunID: "r", NodeID: "clarify", StateRunID: 9, TurnID: id(9, 0)},
	}
	got := transcript(run, scopes).Turns
	if len(got) != 6 {
		t.Fatalf("unexpected projected deliveries: %+v", got)
	}
	for turn, control := range map[string]bool{id(7, 1): true, id(8, 0): false, "generated": true, id(9, 0): false, "live": false, "followup": true} {
		if row, ok := got[turn]; !ok || row.Control != control {
			t.Errorf("%s: got %+v, want control=%t", turn, row, control)
		}
	}
}
