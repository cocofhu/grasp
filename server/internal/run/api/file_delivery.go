package api

import "context"

// FileDeliveryFlags records which Run views can load delivered attachments.
type FileDeliveryFlags interface {
	MarkStateFileDelivery(ctx context.Context, stateRunID uint) error
	MarkConversationFileDelivery(ctx context.Context, runID, nodeID string, iteration int) error
}
