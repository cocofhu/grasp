package turnqueue

import (
	"context"
	"errors"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

// ForwardCancel addresses the exact activation observed by the caller.
// A successful cancellation leaves settlement and removal to its own worker.
func (p *PendingStore) ForwardCancel(ctx context.Context, key, head, claim string) error {
	_, err := p.sendEdit(ctx, key, head, claim, editCancel, []string{head}, "")
	return err
}

// ForwardedAdmission identifies the activation that accepted the input.
// A follow-up inline steer must address that same activation.
type ForwardedAdmission struct {
	Waiting int
	Claim   string
}

// ForwardAdmission sends an immutable payload reference, never user text or
// attachment bytes in the edit table. Only the owner writes the FIFO and receipt.
func (p *PendingStore) ForwardAdmission(ctx context.Context, key string, input KeyedInput, encode func() ([]byte, error)) (ForwardedAdmission, bool, error) {
	requestID, digest := input.ReceiptKey()
	if requestID == "" || digest == "" {
		return ForwardedAdmission{}, false, ErrQueueReplaced
	}
	for range 2 {
		queue, err := p.ReadQueue(ctx, key, false)
		if err != nil || len(queue) == 0 || !queue[0].Started {
			return ForwardedAdmission{Waiting: len(queue)}, false, err
		}
		head := queue[0].ID
		claim, err := p.activeClaim(ctx, key, head)
		if errors.Is(err, ErrQueueReplaced) {
			continue
		}
		if err != nil {
			return ForwardedAdmission{}, true, err
		}
		err = p.sendAdmission(ctx, key, head, claim, encode)
		if errors.Is(err, ErrQueueReplaced) && p.canReroute(ctx, key, head, claim, requestID, digest) {
			continue
		}
		ack := ForwardedAdmission{Waiting: len(queue), Claim: claim}
		if err == nil {
			if latest, readErr := p.ReadQueue(ctx, key, false); readErr == nil {
				ack.Waiting = pendingCount(latest)
			}
		}
		return ack, true, err
	}
	return ForwardedAdmission{}, true, ErrQueueReplaced
}

// The original receipt and chat version fence a concurrent late commit.
func (p *PendingStore) canReroute(ctx context.Context, key, head, claim, requestID, digest string) bool {
	owns, err := p.StillOwnsTurn(key, head, claim)
	if err != nil || owns {
		return false
	}
	saved, err := p.Receipt(ctx, key, requestID, digest)
	return err == nil && saved == ""
}

func pendingCount(queue []PendingTurn) int {
	if len(queue) > 0 && queue[0].Started {
		return len(queue) - 1
	}
	return len(queue)
}

// Use a fresh transfer for each owner. Retrying the same request must not
// extend the lifetime of an edit left at a previous worker.
func (p *PendingStore) sendAdmission(ctx context.Context, key, head, claim string, encode func() ([]byte, error)) error {
	claims := p.Claims()
	if claims == nil {
		return ErrPendingSave
	}
	payload, err := encode()
	if err != nil {
		return err
	}
	ref, release, err := claims.StageTransfer(ctx, payload)
	if err != nil {
		return errors.Join(ErrPendingSave, err)
	}
	defer release()
	_, err = p.sendEdit(ctx, key, head, claim, editAppend, []string{ref}, "")
	return err
}

// The caller can time out or exit while the owner is still committing.
// Join its request reservation first, then verify that both reservations
// overlapped. A sender lost during decoding must never leave a gap in which
// a receipt lookup can report absence before a late append.
func (p *PendingStore) acceptForward(edit turnqueueschema.ChatQueueEdit, item any) (func(), error) {
	keyed, ok := item.(KeyedInput)
	if !ok {
		return nil, ErrQueueReplaced
	}
	requestID, digest := keyed.ReceiptKey()
	if requestID == "" || digest == "" {
		return nil, ErrQueueReplaced
	}
	release, err := p.HoldSubmission(edit.SessionID, requestID)
	if err != nil {
		return nil, err
	}
	live, err := p.Claims().TransferActive(edit.ItemIDs[0])
	if err != nil || !live {
		release()
		if err != nil {
			return nil, ErrPendingSave
		}
		return nil, ErrQueueReplaced
	}
	return release, nil
}

func (s *Session[T]) applyAdmission(ctx context.Context, p *PendingStore, edit turnqueueschema.ChatQueueEdit, guard editGuard[T]) error {
	if s.cfg.DecodeAdmission == nil || len(edit.ItemIDs) != 1 {
		return ErrQueueReplaced
	}
	claims := p.Claims()
	if claims == nil {
		return ErrPendingSave
	}
	data, err := claims.ReadTransfer(ctx, edit.ItemIDs[0])
	if err != nil {
		return err
	}
	item, check, err := s.cfg.DecodeAdmission(data)
	if err != nil {
		return err
	}
	release, err := p.acceptForward(edit, item)
	if err != nil {
		return err
	}
	defer release()
	_, err = s.Enqueue(item, func(active T, hasActive bool, waiting []T) error {
		if err := guard.check(active, hasActive); err != nil {
			return err
		}
		return check(active, hasActive, waiting)
	})
	return err
}
