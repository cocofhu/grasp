package api

import "context"

// DeliveryTarget identifies the conversation receiving an attachment.
type DeliveryTarget struct {
	RunID      string
	NodeID     string
	SessionID  string
	TurnID     string
	ContextID  string
	StateRunID uint
	Iteration  int
}

// DeliveryReceiptWriter inserts the prepared receipt in the current transaction.
type DeliveryReceiptWriter interface {
	InsertDelivery(ctx context.Context) (inserted bool, err error)
}

// DeliveryCommitter persists a receipt together with the receiving conversation.
type DeliveryCommitter interface {
	CommitDelivery(ctx context.Context, target DeliveryTarget, file Attachment, receipt DeliveryReceiptWriter) (inserted bool, err error)
}
