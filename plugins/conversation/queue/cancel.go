package turnqueue

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
)

// CancelTarget describes the original observation. Only an active worker
// receives an edit. A single preparing input can instead be fenced in storage.
type CancelTarget struct {
	State         api.TurnState
	Claim         string
	StopPreparing func() error
}

func cancelKey(session, control string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(session+"\x00"+control)))
}

func validCancelEdit(e turnqueueschema.ChatQueueEdit) bool {
	return len(e.ItemIDs) == 2 && e.ItemIDs[0] != "" && e.ItemIDs[1] != "" && e.ID == cancelKey(e.SessionID, e.ItemIDs[1])
}

// CancelSnapshot loads only the addressed head. Revoking a preparing input
// also requires proof that the snapshot has no waiters.
func (p *PendingStore) CancelSnapshot(ctx context.Context, key, turn string) ([]PendingTurn, error) {
	rows, err := p.ReadQueue(ctx, key, false)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || rows[0].ID != turn || !rows[0].Started {
		return nil, ErrQueueReplaced
	}
	return rows, p.loadPayloads(ctx, rows[:1])
}

// CancelTurn uses the addressed edit itself as a receipt. Its session-scoped
// primary key elects one publisher even for concurrent HTTP and WS requests.
// Keep the decision until session deletion, including rejected waiting targets.
func (p *PendingStore) CancelTurn(ctx context.Context, key, turn, control string, resolve func() (CancelTarget, error)) (api.TurnState, error) {
	db := p.db.WithContext(ctx)
	id := cancelKey(key, control)
	var edit turnqueueschema.ChatQueueEdit
	err := db.Where("id = ?", id).Take(&edit).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		edit, err = p.createCancel(db, key, id, turn, control, resolve)
	}
	if err != nil {
		return api.TurnUnknown, err
	}
	if edit.SessionID != key || edit.Action != int(editCancel) || !slices.Equal(edit.ItemIDs, []string{turn, control}) {
		return api.TurnUnknown, apperr.New(http.StatusConflict, apperr.RequestConflict, "control ID already used for another turn", nil)
	}
	state := api.TurnState(edit.Outcome)
	if edit.Done {
		_, err = editResult(edit)
	} else {
		_, err = p.waitEdit(ctx, edit, turn, "")
	}
	return state, err
}

func (p *PendingStore) createCancel(db *gorm.DB, key, id, turn, control string, resolve func() (CancelTarget, error)) (turnqueueschema.ChatQueueEdit, error) {
	var edit turnqueueschema.ChatQueueEdit
	target, err := resolve()
	if err != nil {
		// A concurrent publisher can stop the turn between our receipt
		// lookup and the head read. Return its decision if it won.
		if db.Where("id = ?", id).Take(&edit).Error == nil {
			return edit, nil
		}
		return edit, err
	}
	now, err := databaseMillis(db)
	if err != nil {
		return edit, err
	}
	edit = turnqueueschema.ChatQueueEdit{
		ID: id, SessionID: key, Claim: target.Claim, ItemIDs: []string{turn, control}, Action: int(editCancel),
		Outcome: string(target.State), ExpiresAt: now + editWindow.Milliseconds(), Done: target.State != api.TurnActive,
	}
	edit.Taken = edit.Done || target.StopPreparing != nil
	if !edit.Taken && edit.Claim == "" {
		return edit, ErrQueueReplaced
	}
	result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&edit)
	if result.Error != nil {
		return edit, result.Error
	}
	if result.RowsAffected == 0 {
		var stored turnqueueschema.ChatQueueEdit
		err = db.Where("id = ?", id).Take(&stored).Error
		return stored, err
	}
	if target.StopPreparing != nil {
		err = p.stopPreparing(&edit, target.StopPreparing)
	}
	return edit, err
}

func (p *PendingStore) stopPreparing(edit *turnqueueschema.ChatQueueEdit, stop func() error) error {
	now, err := databaseMillis(p.db)
	if err == nil && now >= edit.ExpiresAt {
		err = ErrEditExpired
	}
	if err == nil {
		err = stop()
	}
	edit.Done = true
	if err != nil {
		edit.ErrorCode = editErrorCode(err)
	}
	if saveErr := requireRows(p.db.Model(edit).Select("done", "error_code").Updates(edit), 1); saveErr != nil {
		return saveErr
	}
	return nil
}
