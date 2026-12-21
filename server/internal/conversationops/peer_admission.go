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
	n, remote, err := r.pending.ForwardAdmission(context.Background(), id, turn, func() ([]byte, error) {
		return json.Marshal(forwardedInput{Turn: turn, Binding: *turn.Admission, InlineSteer: turn.InlineSteer})
	})
	if errors.Is(err, turnqueue.ErrQueueReplaced) {
		return 0, recoveringTurn()
	}
	if remote || err != nil {
		return n, err
	}
	return queue.Enqueue(turn, turn.checkAdmissionOrder)
}

func (r *Runtime[C]) liveWriter(items []turnqueue.PendingTurn) (string, bool) {
	if len(items) == 0 || !items[0].Started {
		return "", false
	}
	// Context commands never dispatch a prompt or write a reply. A fenced
	// clear revokes their permission to change a closing conversation.
	var head Turn
	if json.Unmarshal(items[0].Payload, &head) != nil || head.Claim == "" || head.Command.ChangesContext() {
		return "", false
	}
	return head.Claim, !r.pending.Abandoned(items[0].Payload)
}

func (r *Runtime[C]) closeRemote(id string, guard func(context.Context) error) error {
	ctx := context.Background()
	stored, err := r.pending.ReadQueue(ctx, id, true)
	if err != nil {
		return err
	}
	if claim, live := r.liveWriter(stored); live {
		if err := guard(ctx); err != nil {
			return err
		}
		err = r.pending.ForwardClose(ctx, id, stored[0].ID, claim)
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
	store := r.pending.Fenced()
	if store == nil {
		return guard(ctx)
	}
	store.Expect(stored)
	err = store.ClearIf(id, stopUnfinished, guard)
	if errors.Is(err, turnqueue.ErrQueueReplaced) {
		return recoveringTurn()
	}
	if err == nil && len(stored) > 0 && stored[0].Started {
		store.RetireClaim(stored[0].Payload)
	}
	return r.finishClear(id, err)
}
