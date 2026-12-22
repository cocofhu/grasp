package conversationops

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/cocofhu/grasp/internal/turnqueue"
)

// AdmissionBinding is checked again under the workspace and session locks
// before committing a new turn. It is never restored as part of a worker.
type AdmissionBinding struct {
	ChatID    string
	Version   uint64
	SandboxID uint
}

type forwardedInput struct {
	Turn        *Turn
	Binding     AdmissionBinding
	InlineSteer bool
}

func (h QueueHooks) decodeAdmission(data []byte) (*Turn, turnqueue.Admit[*Turn], error) {
	var input forwardedInput
	if err := json.Unmarshal(data, &input); err != nil {
		return nil, nil, err
	}
	q := input.Turn
	if h.CheckAdmission == nil || q == nil || q.ID == "" || q.Claim == "" || q.ResumingTurn() || q.SteerTargetID != "" {
		return nil, nil, turnqueue.ErrQueueReplaced
	}
	q.InlineSteer = input.InlineSteer
	q.CheckAdmission = func(ctx context.Context) error { return h.CheckAdmission(ctx, input.Binding) }
	return q, q.checkAdmissionOrder, nil
}

func (r *Runtime[C]) admitPrepared(id string, turn *Turn) (int, error) {
	queue := r.ports.QueueOf(r.acquireLocked(id))
	if !queue.Ready() || turn.Admission == nil {
		return queue.Enqueue(turn, turn.checkAdmissionOrder)
	}
	ack, remote, err := r.pending.ForwardAdmission(context.Background(), id, turn, func() ([]byte, error) {
		return json.Marshal(forwardedInput{Turn: turn, Binding: *turn.Admission, InlineSteer: turn.InlineSteer})
	})
	if errors.Is(err, turnqueue.ErrQueueReplaced) {
		return 0, recoveringTurn()
	}
	if remote || err != nil {
		turn.AdmissionClaim = ack.Claim
		return ack.Waiting, err
	}
	return queue.Enqueue(turn, turn.checkAdmissionOrder)
}

// Validate the same snapshot used for forwarding or a fenced clear, even
// when removal of the sandbox interrupts startup recovery.
func (r *Runtime[C]) remoteQueue(ctx context.Context, id string) ([]turnqueue.PendingTurn, *Turn, error) {
	items, err := r.pending.ReadQueue(ctx, id, true)
	if err != nil {
		return nil, nil, err
	}
	turns, err := decodeSavedQueue(items)
	if err != nil || len(items) == 0 || !items[0].Started {
		return items, nil, err
	}
	abandoned, err := r.pending.Abandoned(items[0].Payload)
	// Context commands never dispatch a prompt or write a reply. A fenced
	// clear revokes their permission to change a closing conversation.
	if err != nil || abandoned || turns[0].Command.ChangesContext() {
		return items, nil, err
	}
	return items, turns[0], nil
}

// A closing guard authorizes settlement of orphaned operations. Plain
// cancellation can only discard inputs that have not reached the guest.
func (r *Runtime[C]) stopRemote(id string, guard func(context.Context) error) error {
	ctx := context.Background()
	stored, head, err := r.remoteQueue(ctx, id)
	if err != nil {
		return r.finishClear(id, err)
	}
	if head != nil && (guard != nil || head.dispatched(true)) {
		if guard != nil {
			if err := guard(ctx); err != nil {
				return err
			}
		}
		return r.forwardCancel(ctx, id, stored[0].ID, head.Claim)
	}
	policy := cancelBeforeDispatch
	if guard != nil || r.recoveryPendingLocked(id) && r.ports.CanResume != nil && !r.ports.CanResume() {
		policy = stopUnfinished
	}
	store := r.pending.Fenced()
	if store == nil && guard != nil {
		return guard(ctx)
	}
	store.Expect(stored)
	err = store.ClearIf(id, policy, guard)
	if errors.Is(err, turnqueue.ErrQueueReplaced) {
		return recoveringTurn()
	}
	if err == nil && len(stored) > 0 && stored[0].Started {
		store.RetireClaim(stored[0].Payload)
	}
	return r.finishClear(id, err)
}

func (r *Runtime[C]) forwardCancel(ctx context.Context, id, head, claim string) error {
	err := r.pending.ForwardCancel(ctx, id, head, claim)
	if errors.Is(err, turnqueue.ErrQueueReplaced) {
		pending, readErr := r.pending.HasPending(id)
		if readErr != nil {
			return readErr
		}
		if pending {
			return recoveringTurn()
		}
		err = nil
	}
	return r.finishClear(id, err)
}
