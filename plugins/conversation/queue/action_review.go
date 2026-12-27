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
	state, err := decodeActions(row.ActionState)
	if err != nil {
		return err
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
				return ErrQueueReplaced
			}
			pending.Waiters = append(pending.Waiters, item.ID)
		}
		b, err := json.Marshal(pending)
		if err != nil {
			return err
		}
		values["review_id"], values["action_state"] = row.TurnID, string(b)
	}
	return requireRows(execution(tx, row.SessionID).Updates(values), 1)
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
	state, err := decodeActions(row.ActionState)
	if err != nil {
		return nil, err
	}
	view := &conversationturn.ActionReview{TurnID: row.ReviewID, Waiting: len(state.Waiters)}
	for _, call := range state.Calls {
		view.Actions = append(view.Actions, call.Action)
	}
	return view, nil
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
		state, err := decodeActions(row.ActionState)
		if err != nil {
			return err
		}
		if err := p.checkWaiters(tx, key, rows, state, choice); err != nil {
			return err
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

func (p *PendingStore) checkWaiters(tx *gorm.DB, key string, rows []turnqueueschema.ChatPendingTurn, state actionState, choice conversationturn.ReviewChoice) error {
	if len(state.Calls) == 0 || len(rows) != len(state.Waiters) {
		return ErrQueueReplaced
	}
	for i, row := range rows {
		if row.Started || row.Position != i || row.ID != state.Waiters[i] {
			return ErrQueueReplaced
		}
	}
	if choice != conversationturn.ReviewCancel || len(rows) == 0 {
		return nil
	}
	if p.onDiscard != nil {
		if err := p.onDiscard(database.WithTx(tx.Statement.Context, tx), key, state.Waiters); err != nil {
			return err
		}
	}
	deleted := tx.Where("session_id = ? AND started = ? AND id IN ?", key, false, state.Waiters).Delete(&turnqueueschema.ChatPendingTurn{})
	return requireRows(deleted, len(rows))
}
