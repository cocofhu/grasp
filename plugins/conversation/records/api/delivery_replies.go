package api

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
)

// FileDeliveryReplies persists the attachments of an assistant reply.
type FileDeliveryReplies interface {
	LockReply(ctx context.Context, target artifactapi.DeliveryTarget) error
	StoreInteraction(ctx context.Context, target artifactapi.DeliveryTarget, questions []models.ReactQuestion, forms []models.ReactForm) error
	AppendDeliveryToReply(ctx context.Context, sessionID, turnID, contextID string, file artifactapi.Attachment) error
}
