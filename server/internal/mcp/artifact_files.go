package mcp

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
)

var _ ArtifactFiles = mcpFiles{}

type mcpFiles struct {
	delivery   api.Delivery
	attachment func(api.Attachment) models.ArtifactAttachment
}

// NewArtifactFiles adapts artifact delivery to MCP attachment values.
func NewArtifactFiles(delivery api.Delivery, attachment func(api.Attachment) models.ArtifactAttachment) ArtifactFiles {
	return mcpFiles{delivery: delivery, attachment: attachment}
}

func (d mcpFiles) Import(ctx context.Context, runID, nodeID, path, name string) (models.ArtifactAttachment, error) {
	file, err := d.delivery.Import(ctx, runID, nodeID, path, name)
	return d.attachment(file), err
}

func (d mcpFiles) SendFile(ctx context.Context, runID, nodeID, path, name, caption string) (models.ArtifactAttachment, error) {
	file, err := d.delivery.SendFile(ctx, runID, nodeID, path, name, caption)
	return d.attachment(file), err
}

func (d mcpFiles) SendExisting(ctx context.Context, runID, nodeID, id string, revision int, caption string) (models.ArtifactAttachment, error) {
	file, err := d.delivery.SendExisting(ctx, runID, nodeID, id, revision, caption)
	return d.attachment(file), err
}
