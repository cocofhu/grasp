package api

import (
	"context"

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
)

// FileDeliveryReplies persists the attachments of an assistant reply.
type FileDeliveryReplies interface {
	AppendDeliveryToReply(ctx context.Context, sessionID, turnID, contextID string, file artifactapi.Attachment) error
}
