package turnqueue

import (
	"context"
	"errors"
	"net/http"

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

// DeleteReceipts participates in the session deletion transaction.
func DeleteReceipts(tx *gorm.DB, sessionID string) error {
	return tx.Where("session_id = ?", sessionID).Delete(&turnqueueschema.ChatReceipt{}).Error
}
