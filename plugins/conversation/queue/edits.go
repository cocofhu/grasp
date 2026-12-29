package turnqueue

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

// EditAction identifies a worker operation, never a second execution path.
type EditAction int

const (
	EditRemove  EditAction = 1
	EditReorder EditAction = 2
	EditSteer   EditAction = 3
	editClose   EditAction = 4
	editAppend  EditAction = 5
	editCancel  EditAction = 6
)

const editWindow = 3 * time.Second

// SteerAdmission binds an inline edit to the activation and its committed
// submission receipt. A manual queue action has neither of these constraints.
type SteerAdmission struct{ Claim, RequestID string }

// ForwardEdit addresses the observed worker. A replacement must never inherit
// an instruction to interrupt the previous worker or reorder its waiters.
// An inline steer supplies the original admission claim for this check.
func (p *PendingStore) ForwardEdit(ctx context.Context, key string, action EditAction, ids []string, admission *SteerAdmission) (SteerOutcome, error) {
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
	var requestID string
	if admission != nil {
		if claim != admission.Claim || action != EditSteer {
			return SteerOutcomeUnset, ErrQueueReplaced
		}
		requestID = admission.RequestID
	}
	return p.sendEdit(ctx, key, queue[0].ID, claim, action, ids, requestID)
}

func (p *PendingStore) sendEdit(ctx context.Context, key, head, claim string, action EditAction, ids []string, requestID string) (SteerOutcome, error) {
	edit := turnqueueschema.ChatQueueEdit{
		ID: rand.Text(), SessionID: key, Claim: claim, Action: int(action),
	}
	for _, id := range ids {
		edit.ItemIDs = append(edit.ItemIDs, strings.TrimSpace(id))
	}
	db := p.db.WithContext(ctx)
	// Requests are normally removed by the caller. Bound crash leftovers
	// without making a worker retry a delivery of unknown outcome.
	if err := db.Where("action <> ? AND expires_at < "+clockMillis(db)+" - ?", editCancel, (24 * time.Hour).Milliseconds()).Delete(&turnqueueschema.ChatQueueEdit{}).Error; err != nil {
		return SteerOutcomeUnset, err
	}
	// Every controller compares this deadline with the primary's clock.
	now, err := databaseMillis(db)
	if err != nil {
		return SteerOutcomeUnset, err
	}
	edit.ExpiresAt = now + editWindow.Milliseconds()
	if err := db.Create(&edit).Error; err != nil {
		return SteerOutcomeUnset, err
	}
	defer p.db.Where("id = ?", edit.ID).Delete(&turnqueueschema.ChatQueueEdit{})
	return p.waitEdit(ctx, edit, head, requestID)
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
	if action == EditReorder {
		_, err := orderedItems(waiting, ids)
		return err
	}
	if !waiting[strings.TrimSpace(ids[0])] {
		return ErrNotFound
	}
	return nil
}

func (p *PendingStore) activeClaim(ctx context.Context, key, id string) (string, error) {
	return readActiveClaim(p.db.WithContext(ctx), key, id)
}

func editResult(row turnqueueschema.ChatQueueEdit) (SteerOutcome, error) {
	if row.ErrorCode != "" {
		return SteerOutcomeUnset, editError(row.ErrorCode)
	}
	if row.Action != int(EditSteer) {
		return SteerOutcomeUnset, nil
	}
	return SteerOutcome(row.Outcome), nil
}

// A steer can run until the current prompt ends. Only the start is subject to
// the short delivery deadline. A taken edit is never assigned a second time.
func (p *PendingStore) waitEdit(ctx context.Context, edit turnqueueschema.ChatQueueEdit, head, requestID string) (SteerOutcome, error) {
	var settled bool
	for delay := 25 * time.Millisecond; ; delay = min(250*time.Millisecond, delay*2) {
		select {
		case <-ctx.Done():
			return SteerOutcomeUnset, ctx.Err()
		case <-time.After(delay):
		}
		var row turnqueueschema.ChatQueueEdit
		err := p.db.WithContext(ctx).Select("action", "taken", "done", "error_code", "steer_outcome", "expires_at").
			Where("id = ?", edit.ID).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return SteerOutcomeUnset, missingEditReply(edit)
		}
		if err != nil {
			return SteerOutcomeUnset, err
		}
		if row.Done {
			return editResult(row)
		}
		// A lost edit reply cannot hide the admission transaction's decision.
		// A later manual steer must still wait for its own reply.
		if row.Taken && requestID != "" {
			out, err := p.steerReceipt(ctx, edit.SessionID, requestID, edit.ItemIDs[0])
			if err != nil || out != SteerOutcomeUnset {
				return out, err
			}
		}
		now, err := databaseMillis(p.db.WithContext(ctx))
		if err != nil {
			return SteerOutcomeUnset, err
		}
		if now < row.ExpiresAt {
			continue
		}
		if settled {
			return SteerOutcomeUnset, missingEditReply(edit)
		}
		if !row.Taken {
			if err := p.withdrawExpired(ctx, edit, head); err != nil {
				return SteerOutcomeUnset, err
			}
			continue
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

// A stale read can race with takeEdit. A successful withdrawal proves the
// worker never received the edit. Otherwise the caller must read again.
func (p *PendingStore) withdrawExpired(ctx context.Context, edit turnqueueschema.ChatQueueEdit, head string) error {
	db := p.db.WithContext(ctx).Where("id = ? AND taken = ? AND expires_at <= "+clockMillis(p.db), edit.ID, false)
	if edit.Action == int(editCancel) {
		// Keep the binding even when delivery expires. A retry cannot
		// obtain a fresh deadline or follow a successor's activation.
		result := db.Model(&turnqueueschema.ChatQueueEdit{}).Updates(map[string]any{
			"taken": true, "done": true, "error_code": editErrorCode(ErrEditExpired),
		})
		return result.Error
	}
	withdrawn := db.Delete(&turnqueueschema.ChatQueueEdit{})
	if withdrawn.Error != nil || withdrawn.RowsAffected == 0 {
		return withdrawn.Error
	}
	owns, err := p.StillOwnsTurn(edit.SessionID, head, edit.Claim)
	if err != nil {
		return err
	}
	if !owns {
		return ErrQueueReplaced
	}
	return ErrEditExpired
}

var (
	// ErrEditExpired confirms that the edit never reached admission.
	ErrEditExpired = apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "queue edit expired before delivery", nil)
	errEditUnknown = apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "queue edit could not be confirmed", nil)
)

// Only a confirmed change of owner is safe to reroute. A lost reply may
// belong to an operation that already committed.
func missingEditReply(edit turnqueueschema.ChatQueueEdit) error {
	if EditAction(edit.Action) == EditSteer {
		return ErrSteerUnconfirmed
	}
	return errEditUnknown
}

// The peer receives a closed set of failures, never a worker's error text,
// parameters or cause. Match wrapped sentinels before generic API codes.
var editFailures = [...]struct {
	code string
	err  error
}{
	{"steer_unconfirmed", ErrSteerUnconfirmed},
	{"queue_replaced", ErrQueueReplaced},
	{"expired", ErrEditExpired},
	{"item_active", ErrItemActive},
	{"item_not_found", ErrNotFound},
	{"remove_active", ErrRemoveActive},
	{"item_id_required", ErrItemIDRequired},
	{"item_count_mismatch", ErrItemCountMismatch},
	{"pending_save", ErrPendingSave},
}

var editRejections = [...]*apperr.Error{
	ErrQueueFull, ErrItemIDsRequired, ErrDuplicateItemID,
	apperr.New(http.StatusConflict, apperr.RequestConflict, "queue request conflicts with the current session", nil),
	// Retain the old code for pending edits recorded by earlier workers.
	apperr.New(http.StatusConflict, conversationcodes.SessionBusy, "session is busy", nil),
	apperr.New(http.StatusConflict, conversationcodes.WorkspaceRecovering, "workspace recovery in progress", nil),
	apperr.New(http.StatusServiceUnavailable, conversationcodes.SessionRecovering, "waiting to reconnect to the active turn", nil),
}

func editErrorCode(err error) string {
	for _, failure := range editFailures {
		if errors.Is(err, failure.err) {
			return failure.code
		}
	}
	if app, ok := errors.AsType[*apperr.Error](err); ok {
		for _, rejection := range editRejections {
			if rejection.Code == app.Code {
				return string(app.Code)
			}
		}
	}
	return "unknown"
}

func editError(code string) error {
	for _, failure := range editFailures {
		if failure.code == code {
			return failure.err
		}
	}
	for _, rejection := range editRejections {
		if string(rejection.Code) == code {
			return rejection
		}
	}
	return errEditUnknown
}

// EditWaiting modifies an unclaimed FIFO using the same snapshot fence and
// withdrawal transaction as a worker. A concurrent activation wins the fence.
func (p *PendingStore) EditWaiting(key string, rows []PendingTurn, action EditAction, ids []string, validate func([]PendingTurn) error, guard func(context.Context) error) ([]PendingTurn, error) {
	if len(rows) == 0 || rows[0].Started || (action != EditReorder && action != EditRemove) {
		return nil, ErrQueueReplaced
	}
	if err := checkTargets(rows, action, ids); err != nil {
		return nil, err
	}
	var next []PendingTurn
	if action == EditRemove {
		next = slices.DeleteFunc(slices.Clone(rows), func(item PendingTurn) bool { return item.ID == strings.TrimSpace(ids[0]) })
	} else {
		byID := make(map[string]PendingTurn, len(rows))
		for _, row := range rows {
			byID[row.ID] = row
		}
		for _, id := range ids {
			next = append(next, byID[strings.TrimSpace(id)])
		}
	}
	if err := validate(next); err != nil {
		return nil, err
	}
	writer := p.Fenced()
	writer.Expect(rows)
	return next, writer.save(key, next, nil, guard)
}
