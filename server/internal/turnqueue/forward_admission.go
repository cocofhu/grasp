package turnqueue

import (
	"bytes"
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/filestore"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

// ForwardCancel addresses the exact activation observed by the caller.
// A successful cancellation leaves settlement and removal to its own worker.
func (p *PendingStore) ForwardCancel(ctx context.Context, key, head, claim string) error {
	_, err := p.sendEdit(ctx, key, head, claim, editCancel, []string{head})
	return err
}

// ForwardAdmission sends an immutable payload reference, never user text or
// attachment bytes in the edit table. Only the owner writes the FIFO and receipt.
func (p *PendingStore) ForwardAdmission(ctx context.Context, key string, input KeyedInput, encode func() ([]byte, error)) (int, bool, error) {
	requestID, digest := input.ReceiptKey()
	if requestID == "" || digest == "" {
		return 0, false, ErrQueueReplaced
	}
	var ref string
	for range 2 {
		queue, err := p.ReadQueue(ctx, key, false)
		if err != nil || len(queue) == 0 || !queue[0].Started {
			return 0, false, err
		}
		head := queue[0].ID
		claim, err := p.activeClaim(ctx, key, head)
		if errors.Is(err, ErrQueueReplaced) {
			continue
		}
		if err != nil {
			return 0, true, err
		}
		if ref == "" {
			ref, err = p.storeAdmission(ctx, encode)
			if err != nil {
				return 0, true, err
			}
		}
		_, err = p.sendEdit(ctx, key, head, claim, editAppend, []string{ref})
		if errors.Is(err, ErrQueueReplaced) && p.canReroute(ctx, key, head, claim, requestID, digest) {
			continue
		}
		if err == nil {
			if latest, readErr := p.ReadQueue(ctx, key, false); readErr == nil {
				return pendingCount(latest), true, nil
			}
		}
		return len(queue), true, err
	}
	return 0, true, ErrQueueReplaced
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

func (p *PendingStore) storeAdmission(ctx context.Context, encode func() ([]byte, error)) (string, error) {
	store, err := filestore.FromDB(p.db)
	if err != nil {
		return "", err
	}
	payload, err := encode()
	if err != nil {
		return "", err
	}
	ref, _, err := store.Put(ctx, bytes.NewReader(payload), filestore.JSON)
	return ref, err
}

// Only the original sender can hold this edit-specific marker. A later
// submission with the same client request ID cannot revive an expired edit.
func forwardMarker(editID string) string { return "forward:" + editID }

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
	live, err := p.Claims().Preparing(forwardMarker(edit.ID))
	if err != nil || !live {
		release()
		if err != nil {
			return nil, ErrPendingSave
		}
		return nil, ErrQueueReplaced
	}
	return release, nil
}

func (s *Session[T]) applyAdmission(ctx context.Context, p *PendingStore, edit turnqueueschema.ChatQueueEdit, accepts func(T) bool) error {
	if s.cfg.DecodeAdmission == nil || len(edit.ItemIDs) != 1 {
		return ErrQueueReplaced
	}
	store, err := filestore.FromDB(p.db)
	if err != nil {
		return err
	}
	data, err := store.Read(ctx, edit.ItemIDs[0])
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
		if !hasActive || !accepts(active) {
			return ErrQueueReplaced
		}
		return check(active, hasActive, waiting)
	})
	return err
}
