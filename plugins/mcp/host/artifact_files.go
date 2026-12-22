package mcp

import (
	"context"

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
)

var _ ArtifactFiles = mcpFiles{}

type mcpFiles struct {
	delivery   artifactapi.Delivery
	attachment func(artifactapi.Attachment) models.ArtifactAttachment
}

// NewArtifactFiles adapts artifact delivery to MCP attachment values.
func NewArtifactFiles(delivery artifactapi.Delivery, attachment func(artifactapi.Attachment) models.ArtifactAttachment) ArtifactFiles {
	return mcpFiles{delivery: delivery, attachment: attachment}
}

func (d mcpFiles) Import(ctx context.Context, sessionID, path, name string) (models.ArtifactAttachment, error) {
	file, err := d.delivery.Import(ctx, sessionID, path, name)
	return d.attachment(file), err
}

func (d mcpFiles) SendFile(ctx context.Context, sessionID, path, name, caption string) (models.ArtifactAttachment, error) {
	file, err := d.delivery.SendFile(ctx, sessionID, path, name, caption)
	return d.attachment(file), err
}

func (d mcpFiles) SendExisting(ctx context.Context, sessionID, id string, revision int, caption string) (models.ArtifactAttachment, error) {
	file, err := d.delivery.SendExisting(ctx, sessionID, id, revision, caption)
	return d.attachment(file), err
}
