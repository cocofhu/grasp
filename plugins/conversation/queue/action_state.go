package turnqueue

import (
	"encoding/json"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

// ActionEvidence retains the original business receipt through worker replay.
// Only the action identifiers of unresolved calls survive turn retirement.
type ActionEvidence struct {
	conversationturn.Action
	Receipt json.RawMessage `json:"receipt,omitempty"`
}

type actionState struct {
	Calls   []ActionEvidence `json:"calls"`
	Waiters []string         `json:"waiters,omitempty"`
}

func decodeActions(raw string) (actionState, error) {
	var a actionState
	if raw == "" {
		return a, nil
	}
	err := json.Unmarshal([]byte(raw), &a)
	return a, err
}

// retirementValues drops all final results once the transcript owns them.
// Only unresolved calls and the ordered identities of their waiters survive.
func retirementValues(row turnqueueschema.ChatExecution, after []PendingTurn) (map[string]any, error) {
	state, err := decodeActions(row.ActionState)
	if err != nil {
		return nil, err
	}
	var pending actionState
	for _, call := range state.Calls {
		if len(call.Receipt) == 0 {
			pending.Calls = append(pending.Calls, call)
		}
	}
	values := map[string]any{"claim": nil, "turn_id": "", "expires_at": 0, "action_state": ""}
	if len(pending.Calls) > 0 {
		for _, item := range after {
			if item.Started {
				return nil, ErrQueueReplaced
			}
			pending.Waiters = append(pending.Waiters, item.ID)
		}
		b, err := json.Marshal(pending)
		if err != nil {
			return nil, err
		}
		values["review_id"], values["action_state"] = row.TurnID, string(b)
	}
	return values, nil
}

// Both the owner's view and a decision require a valid retired checkpoint.
func pendingReview(raw string) (actionState, error) {
	state, err := decodeActions(raw)
	if err != nil {
		return actionState{}, err
	}
	if len(state.Calls) == 0 {
		return actionState{}, ErrQueueReplaced
	}
	for _, call := range state.Calls {
		if call.CallID == "" || len(call.Receipt) != 0 {
			return actionState{}, ErrQueueReplaced
		}
	}
	return state, nil
}

func reviewSnapshot(row turnqueueschema.ChatExecution) (*conversationturn.ActionReview, error) {
	state, err := pendingReview(row.ActionState)
	if err != nil {
		return nil, err
	}
	view := &conversationturn.ActionReview{TurnID: row.ReviewID, Waiting: len(state.Waiters)}
	for _, call := range state.Calls {
		view.Actions = append(view.Actions, call.Action)
	}
	return view, nil
}

// Check the entire locked FIFO for both choices. Returning no IDs means
// that no attachments or drafts should be discarded.
func reviewDiscard(raw string, rows []turnqueueschema.ChatPendingTurn, choice conversationturn.ReviewChoice) ([]string, error) {
	state, err := pendingReview(raw)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(state.Waiters) {
		return nil, ErrQueueReplaced
	}
	for i, row := range rows {
		if row.Started || row.Position != i || row.ID != state.Waiters[i] {
			return nil, ErrQueueReplaced
		}
	}
	if choice == conversationturn.ReviewCancel {
		return state.Waiters, nil
	}
	return nil, nil
}
