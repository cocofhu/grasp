package attachments

import "context"

// DeliveryTarget identifies the conversation receiving an attachment.
type DeliveryTarget struct {
	Claim     string
	SandboxID uint
	SessionID string
	TurnID    string
	ContextID string
}

// DeliveryReceiptWriter inserts the prepared receipt in the current transaction.
type DeliveryReceiptWriter interface {
	InsertDelivery(ctx context.Context) (inserted bool, err error)
}

// DeliveryReplies holds the conversation side of a file publication.
type DeliveryReplies interface {
	LockReply(context.Context, DeliveryTarget) error
	AppendDeliveryToReply(context.Context, string, string, string, Attachment) error
}
