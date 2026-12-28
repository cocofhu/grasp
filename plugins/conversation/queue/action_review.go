package turnqueue

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// ActionEvidenceFor reads a single activation. The same turn may have a new
// claim after takeover, but another turn cannot inherit its evidence.
func (p *PendingStore) ActionEvidenceFor(ctx context.Context, key, id, claim string) ([]ActionEvidence, error) {
	db := database.NewHandle(p.db).For(ctx).WithContext(ctx)
	var row turnqueueschema.ChatExecution
	err := execution(db, key).Select("action_state").Where("turn_id = ? AND claim = ?", id, claim).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrQueueReplaced
	}
	if err != nil {
		return nil, err
	}
	a, err := decodeActions(row.ActionState)
	return a.Calls, err
}

// CheckpointActions is called by the ordered event reader, before publishing
// a delivery or a terminal receipt. An expired observer cannot add evidence.
func (p *PendingStore) CheckpointActions(ctx context.Context, key, id, claim string, calls []ActionEvidence) error {
	b, err := json.Marshal(actionState{Calls: calls})
	if err != nil {
		return err
	}
	db := database.NewHandle(p.db).For(ctx).WithContext(ctx)
	result := execution(db, key).Where("turn_id = ? AND claim = ? AND expires_at > "+clockMillis(db), id, claim).
		UpdateColumn("action_state", string(b))
	if result.Error == nil && result.RowsAffected != 1 {
		return ErrQueueReplaced
	}
	return result.Error
}

// Retire the execution and freeze exactly the remaining FIFO in one edit.
// A crash after transcript commit uses this same path on takeover.
func retireExecution(tx *gorm.DB, row turnqueueschema.ChatExecution, after []PendingTurn) error {
	values, err := retirementValues(row, after)
	if err != nil {
		return err
	}
	return requireRows(execution(tx, row.SessionID).Updates(values), 1)
}

// HasUnfinishedWork also covers a retired operation awaiting a decision with
// no followers. Read the FIFO first: retirement publishes the review in the
// same transaction that removes its head.
func (p *PendingStore) HasUnfinishedWork(keys []string) (bool, error) {
	if !p.enabled() || len(keys) == 0 {
		return false, nil
	}
	if pending, err := p.HasAnyPending(keys); err != nil || pending {
		return pending, err
	}
	var row turnqueueschema.ChatExecution
	result := p.db.Select("session_id").Where("session_id IN ? AND review_id <> ?", keys, "").Limit(1).Find(&row)
	return result.RowsAffected > 0, result.Error
}

// ActionReview projects the safe owner-facing fields only.
func (p *PendingStore) ActionReview(ctx context.Context, key string) (*conversationturn.ActionReview, error) {
	if !p.enabled() {
		return nil, nil
	}
	var row turnqueueschema.ChatExecution
	db := database.NewHandle(p.db).For(ctx).WithContext(ctx)
	result := execution(db, key).Select("review_id, action_state").Where("review_id <> ?", "").Limit(1).Find(&row)
	if result.Error != nil || row.ReviewID == "" {
		return nil, result.Error
	}
	return reviewSnapshot(row)
}

// DecideReview serializes with all FIFO edits. A repeated or stale decision
// observes no matching review, even if another queue is already running.
func (p *PendingStore) DecideReview(ctx context.Context, key, id string, choice conversationturn.ReviewChoice, guard func(context.Context) error) (bool, error) {
	if id == "" || (choice != conversationturn.ReviewContinue && choice != conversationturn.ReviewCancel) {
		return false, ErrQueueReplaced
	}
	changed := false
	db := database.NewHandle(p.db).For(ctx).WithContext(ctx)
	err := db.Transaction(func(tx *gorm.DB) error {
		rows, err := lockAndReadQueue(tx, key, guard)
		if err != nil {
			return err
		}
		var row turnqueueschema.ChatExecution
		result := execution(tx, key).Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("review_id = ? AND claim IS NULL", id).Limit(1).Find(&row)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		discard, err := reviewDiscard(row.ActionState, rows, choice)
		if err != nil {
			return err
		}
		if len(discard) != 0 {
			if err := p.discardReviewedTurns(tx, key, discard); err != nil {
				return err
			}
		}
		updated := execution(tx, key).Where("review_id = ?", id).Updates(map[string]any{"review_id": "", "action_state": ""})
		changed = true
		return requireRows(updated, 1)
	})
	if err != nil {
		return false, err
	}
	if changed {
		p.Notify(key)
	}
	return changed, nil
}

func (p *PendingStore) discardReviewedTurns(tx *gorm.DB, key string, ids []string) error {
	if p.onDiscard != nil {
		if err := p.onDiscard(database.WithTx(tx.Statement.Context, tx), key, ids); err != nil {
			return err
		}
	}
	deleted := tx.Where("session_id = ? AND started = ? AND id IN ?", key, false, ids).Delete(&turnqueueschema.ChatPendingTurn{})
	return requireRows(deleted, len(ids))
}
