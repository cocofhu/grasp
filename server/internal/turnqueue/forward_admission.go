package turnqueue

import (
	"bytes"
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/filestore"
)

// ForwardClose addresses only the head checked by the caller's closing guard.
// A successful cancellation leaves settlement and removal to its own worker.
func (p *PendingStore) ForwardClose(ctx context.Context, key, head, claim string) error {
	_, err := p.sendEdit(ctx, key, head, claim, editClose, []string{head})
	return err
}

// ForwardAdmission sends an immutable payload reference, never user text or
// attachment bytes in the edit table. Only the owner writes the FIFO and receipt.
func (p *PendingStore) ForwardAdmission(ctx context.Context, key string, input KeyedInput, encode func() ([]byte, error)) (int, bool, error) {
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
		if errors.Is(err, ErrQueueReplaced) && p.canReroute(ctx, key, head, claim, input) {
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

// No request ID means an ambiguous edit cannot be retried. For a keyed
// input the original receipt and chat version fence a concurrent late commit.
func (p *PendingStore) canReroute(ctx context.Context, key, head, claim string, input KeyedInput) bool {
	requestID, digest := input.ReceiptKey()
	if requestID == "" {
		return false
	}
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

func (s *Session[T]) applyAdmission(ctx context.Context, p *PendingStore, ref string, accepts func(T) bool) error {
	if s.cfg.DecodeAdmission == nil {
		return ErrQueueReplaced
	}
	store, err := filestore.FromDB(p.db)
	if err != nil {
		return err
	}
	data, err := store.Read(ctx, ref)
	if err != nil {
		return err
	}
	item, check, err := s.cfg.DecodeAdmission(data)
	if err != nil {
		return err
	}
	_, err = s.Enqueue(item, func(active T, hasActive bool, waiting []T) error {
		if !hasActive || !accepts(active) {
			return ErrQueueReplaced
		}
		return check(active, hasActive, waiting)
	})
	return err
}
