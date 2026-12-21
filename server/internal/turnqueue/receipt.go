package turnqueue

import (
	"context"
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

// KeyedInput identifies a user request before attachment and reference resolution.
type KeyedInput interface {
	ReceiptKey() (requestID, digest string)
}

// Receipt returns the original admission even after its queue item is gone.
// An empty ID and nil error is the only authoritative absence.
func (p *PendingStore) Receipt(ctx context.Context, sessionID, requestID, digest string) (string, error) {
	if !p.enabled() {
		return "", errors.New("message receipt store unavailable")
	}
	var row turnqueueschema.ChatReceipt
	err := p.db.WithContext(ctx).Where("session_id = ? AND request_id = ?", sessionID, requestID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if digest != "" && row.Digest != digest {
		return "", apperr.New(http.StatusConflict, apperr.RequestConflict, "message ID already used with different content", nil)
	}
	return row.TurnID, nil
}

// SaveSteerReceipt completes the existing admission. A lost write response
// may require repeating the same update, never another delivery to the agent.
func (p *PendingStore) SaveSteerReceipt(ctx context.Context, sessionID, requestID, turnID string, result SteerOutcome) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var err error
	for range 3 {
		entry := p.db.WithContext(ctx).Model(&turnqueueschema.ChatReceipt{}).
			Where("session_id = ? AND request_id = ? AND turn_id = ? AND steer_outcome = ?", sessionID, requestID, turnID, "").
			UpdateColumn("steer_outcome", string(result))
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
	return SteerOutcome(row.SteerOutcome), err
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
			return SteerOutcomeUnset, apperr.New(http.StatusServiceUnavailable, apperr.SessionRecovering, "steer delivery pending", nil)
		case <-time.After(delay):
		}
	}
}

// DeleteReceipts participates in the session deletion transaction.
func DeleteReceipts(tx *gorm.DB, sessionID string) error {
	return tx.Where("session_id = ?", sessionID).Delete(&turnqueueschema.ChatReceipt{}).Error
}
