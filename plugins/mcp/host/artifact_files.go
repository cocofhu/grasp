package mcp

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

var _ toolregistry.ArtifactFiles = mcpFiles{}

type mcpFiles struct {
	delivery   attachments.Delivery
	attachment func(attachments.Attachment) attachments.ArtifactAttachment
}

// NewArtifactFiles adapts artifact delivery to MCP attachment values.
func NewArtifactFiles(delivery attachments.Delivery, attachment func(attachments.Attachment) attachments.ArtifactAttachment) toolregistry.ArtifactFiles {
	return mcpFiles{delivery: delivery, attachment: attachment}
}

func (d mcpFiles) Import(ctx context.Context, sessionID, path, name string) (attachments.ArtifactAttachment, error) {
	file, err := d.delivery.Import(ctx, sessionID, path, name)
	return d.attachment(file), err
}

func (d mcpFiles) SendFile(ctx context.Context, sessionID, path, name, caption string) (attachments.ArtifactAttachment, error) {
	file, err := d.delivery.SendFile(ctx, sessionID, path, name, caption)
	return d.attachment(file), err
}

func (d mcpFiles) SendExisting(ctx context.Context, sessionID, id string, revision int, caption string) (attachments.ArtifactAttachment, error) {
	file, err := d.delivery.SendExisting(ctx, sessionID, id, revision, caption)
	return d.attachment(file), err
}
