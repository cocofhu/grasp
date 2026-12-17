package api

import "context"

// FileDeliveryFlags records which Run views can load delivered attachments.
type FileDeliveryFlags interface {
	MarkStateFileDelivery(ctx context.Context, stateRunID uint) error
}
