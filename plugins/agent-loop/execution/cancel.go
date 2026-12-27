package conversationops

import (
	"context"
	"encoding/json"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

// ActiveCancelTarget addresses exactly one activation. Local and remote
// delivery use the same SQL edit and the same worker transition gate.
func (r *Runtime[C]) ActiveCancelTarget(ctx context.Context, id, turn string) (turnqueue.CancelTarget, error) {
	var target turnqueue.CancelTarget
	rows, err := r.pending.CancelSnapshot(ctx, id, turn)
	if err != nil {
		return target, err
	}
	var head Turn
	if json.Unmarshal(rows[0].Payload, &head) != nil || head.ID != turn || head.Claim == "" {
		return target, recoveringTurn()
	}
	target.State, target.Claim = conversationapi.TurnActive, head.Claim
	if chat := r.Lookup(id); chat != nil {
		if item, ok := r.ports.QueueOf(chat).Active(); ok {
			if item.Claim != head.Claim {
				return target, recoveringTurn()
			}
			return target, nil
		}
	}
	abandoned, err := r.pending.Abandoned(rows[0].Payload)
	if err != nil {
		return target, err
	}
	// A detached worker cannot acknowledge a stop during preparation.
	// Only revoke a lone, still-undispatched input under its exact snapshot.
	if len(rows) == 1 && !head.dispatched(true) {
		target.StopPreparing = func() error { return r.stopPreparing(id, rows, cancelBeforeDispatch) }
	} else if abandoned {
		if len(rows) != 1 || !r.Deferred(id) || r.ports.CanResume == nil || r.ports.CanResume() || head.PendingResult != nil {
			return target, recoveringTurn()
		}
		target.StopPreparing = func() error { return r.stopPreparing(id, rows, stopUnfinished) }
	}
	return target, nil
}

func (r *Runtime[C]) stopPreparing(id string, rows []turnqueue.PendingTurn, policy turnqueue.ClearPolicy) error {
	_, unlock := r.lockSession(id)
	defer unlock()
	writer := r.pending.Fenced()
	writer.Expect(rows)
	if err := writer.Clear(id, policy); err != nil {
		return err
	}
	r.finishRecovery(id)
	return nil
}
