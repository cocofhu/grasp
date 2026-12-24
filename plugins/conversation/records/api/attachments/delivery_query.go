package attachments

import "context"

// ConversationReads reads delivered attachments for an individual Conversation turn.
type ConversationReads interface {
	ConversationDeliveries(ctx context.Context, sessionID, turnID string) ([]Attachment, error)
}
