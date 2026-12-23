package turnqueue

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

// KeyedInput identifies a user request before attachment and reference resolution.
type KeyedInput interface {
	ReceiptKey() (requestID, digest string)
}

// HoldSubmission publishes preparation across controllers without serializing
// concurrent retries. Only a committed receipt can authorize execution.
func (p *PendingStore) HoldSubmission(sessionID, requestID string) (func(), error) {
	claims := p.Claims()
	if claims == nil {
		return nil, ErrPendingSave
	}
	release, err := claims.HoldPreparation(sessionID + "\x00" + requestID)
	if err != nil {
		return nil, errors.Join(ErrPendingSave, err)
	}
	return release, nil
}

// Preparing is conservative on storage failures. A durable positive receipt
// still takes precedence, but an unobservable reservation cannot imply absence.
func (p *PendingStore) Preparing(sessionID, requestID string) bool {
	claims := p.Claims()
	if claims == nil {
		return true
	}
	busy, err := claims.Preparing(sessionID + "\x00" + requestID)
	return busy || err != nil
}

// An unreadable receipt cannot prove absence or a client request conflict.
func receiptUnavailable(err error) error {
	return apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "message receipt store unavailable", nil)
}

// Receipt returns the original admission even after its queue item is gone.
// An empty ID means no receipt has committed at the time of this read.
func (p *PendingStore) Receipt(ctx context.Context, sessionID, requestID, digest string) (string, error) {
	if !p.enabled() {
		return "", receiptUnavailable(nil)
	}
	var row turnqueueschema.ChatReceipt
	err := p.db.WithContext(ctx).Where("session_id = ? AND request_id = ?", sessionID, requestID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", receiptUnavailable(err)
	}
	if digest != "" && row.Digest != digest {
		return "", apperr.New(http.StatusConflict, apperr.RequestConflict, "message ID already used with different content", nil)
	}
	return row.TurnID, nil
}

type joinedReceipt struct{ requestID, turnID string }

// RecordJoined belongs to a single fenced FIFO. Another steer cannot be
// delivered before its own durable claim flushes any previous decision.
func (p *PendingStore) RecordJoined(requestID, turnID string) {
	if p != nil && p.fenced && requestID != "" {
		p.joined = &joinedReceipt{requestID: requestID, turnID: turnID}
	}
}

func updateSteerReceipt(tx *gorm.DB, sessionID, requestID, turnID string, result SteerOutcome) *gorm.DB {
	return tx.Model(&turnqueueschema.ChatReceipt{}).
		Where("session_id = ? AND request_id = ? AND turn_id = ? AND steer_outcome = ?", sessionID, requestID, turnID, "").
		UpdateColumn("steer_outcome", string(result))
}

// The worker can start and finish the input before the submitting
// controller sees admission. Commit next with activation, preserving
// any queued or joined decision that already reached the client.
func recordStandaloneSteer(tx *gorm.DB, key string, previous []turnqueueschema.ChatPendingTurn, head PendingTurn) error {
	if !head.standaloneSteer {
		return nil
	}
	if len(previous) > 0 && previous[0].Started && previous[0].ID == head.ID {
		return nil
	}
	return commitSteerDecision(tx, key, head.RequestID, head.ID, SteerOutcomeNext)
}

func (r *joinedReceipt) flush(tx *gorm.DB, id string) error {
	return commitSteerDecision(tx, id, r.requestID, r.turnID, SteerOutcomeJoined)
}

// A zero-row update can mean a concurrent decision or a skipped write.
// Resolve it inside the FIFO transaction before authorizing dispatch.
func commitSteerDecision(tx *gorm.DB, id, requestID, turnID string, outcome SteerOutcome) error {
	entry := updateSteerReceipt(tx, id, requestID, turnID, outcome)
	if entry.Error != nil || entry.RowsAffected == 1 {
		return entry.Error
	}
	saved, err := NewPendingStore(tx).steerReceipt(tx.Statement.Context, id, requestID, turnID)
	// A user may explicitly steer an earlier waiter into a later turn.
	// Its original submission result survives both joining and activation.
	if err == nil && (saved == SteerOutcomeQueued || saved == SteerOutcomeNext || saved == SteerOutcomeJoined) {
		return nil
	}
	return errors.Join(err, ErrPendingSave)
}

// ConfirmSteer handles a live or replayed user_steer. The input UUID is
// unique within the session. A late event cannot replace a settled decision.
func (p *PendingStore) ConfirmSteer(sessionID, turnID string) error {
	if !p.enabled() {
		return nil
	}
	return p.db.Model(&turnqueueschema.ChatReceipt{}).
		Where("session_id = ? AND turn_id = ? AND steer_outcome = ?", sessionID, turnID, "").
		UpdateColumn("steer_outcome", string(SteerOutcomeJoined)).Error
}

// SettleSteer reconciles a late edit with the exact admission. An item
// disappearing from the FIFO alone never proves that it ran.
func (p *PendingStore) SettleSteer(ctx context.Context, sessionID, requestID, turnID string, out SteerOutcome, err error) (SteerOutcome, error) {
	if errors.Is(err, ErrSteerUnconfirmed) {
		return p.WaitSteerReceipt(ctx, sessionID, requestID, turnID)
	}
	if errors.Is(err, ErrQueueReplaced) {
		out, err = p.settleAfterReplacement(ctx, sessionID, requestID, turnID, err)
	} else if err == nil {
		err = p.SaveSteerReceipt(context.WithoutCancel(ctx), sessionID, requestID, turnID, out)
	}
	if err != nil {
		saved, readErr := p.steerReceipt(ctx, sessionID, requestID, turnID)
		if readErr != nil && !errors.Is(readErr, gorm.ErrRecordNotFound) {
			return SteerOutcomeUnset, readErr
		}
		if readErr == nil && saved != SteerOutcomeUnset {
			return saved, nil
		}
	}
	return out, err
}

// Losing the addressed activation retires only the edit. Lock the input
// before its receipt, in the same order as activation and withdrawal.
func (p *PendingStore) settleAfterReplacement(ctx context.Context, sessionID, requestID, turnID string, cause error) (SteerOutcome, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	var out SteerOutcome
	err := p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockQueueEdit(tx, sessionID, nil); err != nil {
			return err
		}
		lock := clause.Locking{Strength: "UPDATE"}
		var item turnqueueschema.ChatPendingTurn
		found := tx.Clauses(lock).Select("started", "payload").
			Where("session_id = ? AND id = ?", sessionID, turnID).Limit(1).Find(&item)
		if found.Error != nil {
			return found.Error
		}
		saved, err := NewPendingStore(tx.Clauses(lock)).steerReceipt(ctx, sessionID, requestID, turnID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil || saved != SteerOutcomeUnset || found.RowsAffected == 0 {
			out = saved
			return err
		}
		// A concurrent delivery intent is not an executable waiter.
		var marker struct{ SteerTargetID string }
		if err := json.Unmarshal(item.Payload, &marker); err != nil {
			return err
		}
		if marker.SteerTargetID != "" {
			return nil
		}
		out = SteerOutcomeQueued
		if item.Started {
			out = SteerOutcomeNext
		}
		return requireRows(updateSteerReceipt(tx, sessionID, requestID, turnID, out), 1)
	})
	if err != nil {
		return SteerOutcomeUnset, receiptUnavailable(err)
	}
	if out == SteerOutcomeUnset {
		return out, cause
	}
	return out, nil
}

// SaveSteerReceipt completes the existing admission. A lost write response
// may require repeating the same update, never another delivery to the agent.
func (p *PendingStore) SaveSteerReceipt(ctx context.Context, sessionID, requestID, turnID string, result SteerOutcome) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var err error
	for range 3 {
		entry := updateSteerReceipt(p.db.WithContext(ctx), sessionID, requestID, turnID, result)
		if entry.Error == nil && entry.RowsAffected == 1 {
			return nil
		}
		saved, readErr := p.steerReceipt(ctx, sessionID, requestID, turnID)
		if readErr == nil && saved == result {
			return nil
		}
		err = errors.Join(entry.Error, readErr, ErrPendingSave)
		if saved != SteerOutcomeUnset || ctx.Err() != nil {
			break
		}
	}
	return err
}

func (p *PendingStore) steerReceipt(ctx context.Context, sessionID, requestID, turnID string) (SteerOutcome, error) {
	var row turnqueueschema.ChatReceipt
	err := p.db.WithContext(ctx).Select("steer_outcome").
		Where("session_id = ? AND request_id = ? AND turn_id = ?", sessionID, requestID, turnID).Take(&row).Error
	if err != nil {
		return SteerOutcomeUnset, receiptUnavailable(err)
	}
	return SteerOutcome(row.SteerOutcome), nil
}

// An accepted inline steer has an empty outcome until delivery settles.
// Never infer a failed delivery from an empty FIFO on another controller.
func (p *PendingStore) WaitSteerReceipt(ctx context.Context, sessionID, requestID, turnID string) (SteerOutcome, error) {
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for delay := 25 * time.Millisecond; ; delay = min(delay*2, 500*time.Millisecond) {
		out, err := p.steerReceipt(ctx, sessionID, requestID, turnID)
		if err != nil || out != SteerOutcomeUnset {
			return out, err
		}
		select {
		case <-ctx.Done():
			return SteerOutcomeUnset, ctx.Err()
		case <-deadline.C:
			return p.checkSteerTimeout(ctx, sessionID, requestID, turnID)
		case <-time.After(delay):
		}
	}
}

// Once recovery has retired an unresolved intent, delivery is unknown.
// Read the receipt last so a concurrent atomic completion wins.
func (p *PendingStore) checkSteerTimeout(ctx context.Context, sessionID, requestID, turnID string) (SteerOutcome, error) {
	var pending int64
	err := p.db.WithContext(ctx).Model(&turnqueueschema.ChatPendingTurn{}).
		Where("session_id = ? AND id = ?", sessionID, turnID).Count(&pending).Error
	if err != nil {
		return SteerOutcomeUnset, receiptUnavailable(err)
	}
	out, err := p.steerReceipt(ctx, sessionID, requestID, turnID)
	if err != nil || out != SteerOutcomeUnset {
		return out, err
	}
	if pending == 0 {
		return SteerOutcomeUnset, apperr.New(http.StatusConflict, conversationcodes.SteerDeliveryUnknown, "steer delivery could not be confirmed", nil)
	}
	return SteerOutcomeUnset, apperr.New(http.StatusServiceUnavailable, conversationcodes.SessionRecovering, "steer delivery pending", nil)
}

// DeleteReceipts participates in the session deletion transaction.
func DeleteReceipts(tx *gorm.DB, sessionID string) error {
	for _, table := range []any{&turnqueueschema.ChatExecution{}, &turnqueueschema.ChatStreamFrame{}, &turnqueueschema.ChatQueueEdit{}, &turnqueueschema.ChatReceipt{}} {
		if err := tx.Where("session_id = ?", sessionID).Delete(table).Error; err != nil {
			return err
		}
	}
	return nil
}
