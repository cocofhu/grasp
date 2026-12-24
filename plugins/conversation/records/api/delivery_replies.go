package api

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

// FileDeliveryReplies persists the attachments of an assistant reply.
type FileDeliveryReplies interface {
	attachments.DeliveryReplies
	StoreInteraction(ctx context.Context, target attachments.DeliveryTarget, questions []message.ReactQuestion, forms []message.ReactForm) error
}
