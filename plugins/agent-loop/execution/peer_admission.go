package conversationops

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

// AdmissionBinding is checked again under the workspace and session locks
// before committing a new turn. It is never restored as part of a worker.
type AdmissionBinding struct {
	Attachments map[string]bool
	TurnID      string
	ChatID      string
	Version     uint64
	SandboxID   uint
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
	for range 2 {
		if err := queue.RefreshWaiting(); err != nil {
			return 0, err
		}
		if !queue.Ready() || turn.Admission == nil {
			n, err := queue.Enqueue(turn, turn.checkAdmissionOrder)
			if errors.Is(err, turnqueue.ErrQueueReplaced) && turn.Admission != nil {
				continue
			}
			return n, err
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
		if ack.Waiting == 0 {
			return queue.Enqueue(turn, turn.checkAdmissionOrder)
		}
		n, err := r.appendWaiting(id, queue, turn)
		if !errors.Is(err, turnqueue.ErrQueueReplaced) {
			return n, err
		}
	}
	return 0, recoveringTurn()
}

// An unstarted queue has no worker address. Claim and append in one
// transaction. ClaimSaved checks the original snapshot before starting a pump.
func (r *Runtime[C]) appendWaiting(id string, queue *turnqueue.Session[*Turn], turn *Turn) (int, error) {
	rows, err := r.pending.ReadQueue(context.Background(), id, true)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 || rows[0].Started {
		return 0, turnqueue.ErrQueueReplaced
	}
	items, err := decodeSavedQueue(rows)
	if err != nil {
		return 0, err
	}
	if err := turn.checkAdmissionOrder(nil, false, items); err != nil {
		return 0, err
	}
	if len(items) >= queueCapacity {
		return 0, turnqueue.ErrQueueFull
	}
	if err := queue.ClaimSaved(append(items, turn), rows); err != nil {
		return 0, err
	}
	return len(items) + 1, nil
}

// EditWaiting returns false when the current execution must handle the edit.
func (r *Runtime[C]) EditWaiting(ctx context.Context, id string, action turnqueue.EditAction, ids []string, guard func(context.Context) error) (bool, error) {
	_, unlock := r.lockSession(id)
	defer unlock()
	for range 2 {
		rows, err := r.pending.ReadQueue(ctx, id, true)
		if err != nil || len(rows) == 0 || rows[0].Started {
			return false, err
		}
		if _, err := decodeSavedQueue(rows); err != nil {
			return true, err
		}
		var turns []*Turn
		next, err := r.pending.EditWaiting(id, rows, action, ids, func(items []turnqueue.PendingTurn) error {
			var err error
			turns, err = decodeSavedQueue(items)
			return err
		}, guard)
		if errors.Is(err, turnqueue.ErrQueueReplaced) {
			continue
		}
		if err == nil && len(next) == 0 {
			r.finishRecovery(id)
		} else if err == nil && !r.recoveryPendingLocked(id) {
			// Editing an offline FIFO must not start a worker, even on a
			// peer that has yet to discover the deferred queue.
			target, readErr := r.ports.LoadSession(id)
			if readErr == nil && !r.sandboxOffline(target) {
				_ = r.ports.QueueOf(r.acquireLocked(id)).ClaimSaved(turns, next)
			}
		}
		return true, err
	}
	return false, nil
}

// Save only under the expired claim. A concurrent takeover or transcript
// commit is resolved by the records transaction and the expected FIFO.
func (r *Runtime[C]) commitInterrupted(id string, head *Turn) error {
	if r.ports.CommitInterrupted == nil {
		return recoveringTurn()
	}
	err := r.ports.CommitInterrupted(id, head)
	if errors.Is(err, turnqueue.ErrQueueReplaced) {
		return recoveringTurn()
	}
	return err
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
	if errors.Is(err, sql.ErrNoRows) {
		// The worker may have retired between reading the FIFO and checking
		// its claim. Only accept an empty queue. The subsequent guarded clear
		// still fences that empty snapshot against a new admission.
		return nil, nil, r.checkRetiredCancel(id)
	}
	if err == nil && abandoned && turns[0].PendingResult != nil {
		err = r.commitInterrupted(id, turns[0])
	}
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
	return r.finishClear(id, err)
}

func (r *Runtime[C]) forwardCancel(ctx context.Context, id, head, claim string) error {
	err := r.pending.ForwardCancel(ctx, id, head, claim)
	if errors.Is(err, turnqueue.ErrQueueReplaced) {
		if err := r.checkRetiredCancel(id); err != nil {
			return err
		}
		err = nil
	}
	return r.finishClear(id, err)
}

// A turn can finish while cancellation waits for its transition gate.
// Acknowledge an empty queue, but never follow a successor on a stale request.
func (r *Runtime[C]) checkRetiredCancel(id string) error {
	pending, err := r.pending.HasPending(id)
	if err != nil {
		return err
	}
	if pending {
		return recoveringTurn()
	}
	return nil
}
