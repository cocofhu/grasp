package turnqueue

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

// EditAction identifies a worker operation, never a second execution path.
type EditAction int

const (
	EditRemove  EditAction = 1
	EditReorder EditAction = 2
	EditSteer   EditAction = 3
	editClose   EditAction = 4
	editAppend  EditAction = 5
)

const editWindow = 3 * time.Second

// ForwardEdit addresses the observed worker. A replacement must never inherit
// an instruction to interrupt the previous worker or reorder its waiters.
func (p *PendingStore) ForwardEdit(ctx context.Context, key string, action EditAction, ids []string) (SteerOutcome, error) {
	queue, err := p.ReadQueue(ctx, key, false)
	if err != nil {
		return SteerOutcomeUnset, err
	}
	if action == EditReorder && len(ids) == 0 && len(queue) == 0 {
		return SteerOutcomeUnset, nil
	}
	if err := checkTargets(queue, action, ids); err != nil {
		return SteerOutcomeUnset, err
	}
	if len(queue) == 0 || !queue[0].Started {
		return SteerOutcomeUnset, ErrQueueReplaced
	}
	claim, err := p.activeClaim(ctx, key, queue[0].ID)
	if err != nil {
		return SteerOutcomeUnset, err
	}
	return p.sendEdit(ctx, key, queue[0].ID, claim, action, ids)
}

func (p *PendingStore) sendEdit(ctx context.Context, key, head, claim string, action EditAction, ids []string) (SteerOutcome, error) {
	edit := turnqueueschema.ChatQueueEdit{
		ID: rand.Text(), SessionID: key, Claim: claim, Action: int(action),
		ExpiresAt: time.Now().Add(editWindow).UnixMilli(),
	}
	for _, id := range ids {
		edit.ItemIDs = append(edit.ItemIDs, strings.TrimSpace(id))
	}
	db := p.db.WithContext(ctx)
	// Requests are normally removed by the caller. Bound crash leftovers
	// without making a worker retry a delivery of unknown outcome.
	if err := db.Where("expires_at < ?", time.Now().Add(-24*time.Hour).UnixMilli()).Delete(&turnqueueschema.ChatQueueEdit{}).Error; err != nil {
		return SteerOutcomeUnset, err
	}
	if err := db.Create(&edit).Error; err != nil {
		return SteerOutcomeUnset, err
	}
	defer p.db.Where("id = ?", edit.ID).Delete(&turnqueueschema.ChatQueueEdit{})
	return p.waitEdit(ctx, edit, head)
}

func checkTargets(queue []PendingTurn, action EditAction, ids []string) error {
	if action != EditReorder && len(ids) != 1 {
		return ErrItemIDRequired
	}
	waiting := make(map[string]bool, len(queue))
	for _, turn := range queue {
		if !turn.Started {
			waiting[turn.ID] = true
			continue
		}
		if action != EditReorder && strings.TrimSpace(ids[0]) == turn.ID {
			if action == EditSteer {
				return ErrItemActive
			}
			return ErrRemoveActive
		}
	}
	if action == EditReorder && (len(ids) == 0 || len(ids) != len(waiting)) {
		return ErrQueueReplaced
	}
	for _, id := range ids {
		if !waiting[strings.TrimSpace(id)] {
			if action == EditReorder {
				return ErrQueueReplaced
			}
			return ErrNotFound
		}
		delete(waiting, strings.TrimSpace(id))
	}
	return nil
}

func (p *PendingStore) activeClaim(ctx context.Context, key, id string) (string, error) {
	var row turnqueueschema.ChatPendingTurn
	err := p.db.WithContext(ctx).Select("payload").Where("session_id = ? AND id = ? AND started = ?", key, id, true).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrQueueReplaced
	}
	if err != nil {
		return "", err
	}
	var head struct{ Claim string }
	if err := json.Unmarshal(row.Payload, &head); err != nil {
		return "", err
	}
	if head.Claim == "" {
		return "", ErrQueueReplaced
	}
	return head.Claim, nil
}

// A steer can run until the current prompt ends. Only the start is subject to
// the short delivery deadline. A taken edit is never assigned a second time.
func (p *PendingStore) waitEdit(ctx context.Context, edit turnqueueschema.ChatQueueEdit, head string) (SteerOutcome, error) {
	var settled bool
	for delay := 25 * time.Millisecond; ; delay = min(250*time.Millisecond, delay*2) {
		select {
		case <-ctx.Done():
			return SteerOutcomeUnset, ctx.Err()
		case <-time.After(delay):
		}
		var row turnqueueschema.ChatQueueEdit
		err := p.db.WithContext(ctx).Select("taken", "done", "applied", "steer_outcome").Where("id = ?", edit.ID).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SteerOutcomeUnset, ErrQueueReplaced
		}
		if err != nil {
			return SteerOutcomeUnset, err
		}
		if row.Done {
			if !row.Applied {
				if SteerOutcome(row.SteerOutcome) == unconfirmedEdit {
					return SteerOutcomeUnset, errors.Join(ErrQueueReplaced, ErrSteerUnconfirmed)
				}
				return SteerOutcomeUnset, ErrQueueReplaced
			}
			return SteerOutcome(row.SteerOutcome), nil
		}
		if time.Now().UnixMilli() < edit.ExpiresAt {
			continue
		}
		if settled || !row.Taken {
			return SteerOutcomeUnset, ErrQueueReplaced
		}
		// A joined steer can retire the head before the reply is published.
		// Read the reply a final time after observing that transition.
		ok, err := p.StillOwnsTurn(edit.SessionID, head, edit.Claim)
		if err != nil {
			return SteerOutcomeUnset, err
		}
		settled = !ok || edit.Action != int(EditSteer)
	}
}
