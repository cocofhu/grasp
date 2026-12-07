package artifact

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/internal/app"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
)

type deliveryAdapter struct {
	legacy *LegacyDelivery
}

// DeliveryOf exposes the existing delivery behavior through the module API.
func DeliveryOf(legacy *LegacyDelivery) api.Delivery {
	return deliveryAdapter{legacy: legacy}
}

func (d deliveryAdapter) Import(ctx context.Context, runID, nodeID, path, name string) (api.Attachment, error) {
	file, err := d.legacy.Import(ctx, runID, nodeID, path, name)
	return app.ToAttachment(file), err
}

func (d deliveryAdapter) SendFile(ctx context.Context, runID, nodeID, path, name, caption string) (api.Attachment, error) {
	file, err := d.legacy.SendFile(ctx, runID, nodeID, path, name, caption)
	return app.ToAttachment(file), err
}

func (d deliveryAdapter) SendExisting(ctx context.Context, runID, nodeID, id string, revision int, caption string) (api.Attachment, error) {
	file, err := d.legacy.SendExisting(ctx, runID, nodeID, id, revision, caption)
	return app.ToAttachment(file), err
}

type mcpFiles struct {
	delivery api.Delivery
}

func MCPFiles(delivery api.Delivery) mcp.ArtifactFiles {
	return mcpFiles{delivery: delivery}
}

func (d mcpFiles) Import(ctx context.Context, runID, nodeID, path, name string) (models.ArtifactAttachment, error) {
	file, err := d.delivery.Import(ctx, runID, nodeID, path, name)
	return LegacyAttachment(file), err
}

func (d mcpFiles) SendFile(ctx context.Context, runID, nodeID, path, name, caption string) (models.ArtifactAttachment, error) {
	file, err := d.delivery.SendFile(ctx, runID, nodeID, path, name, caption)
	return LegacyAttachment(file), err
}

func (d mcpFiles) SendExisting(ctx context.Context, runID, nodeID, id string, revision int, caption string) (models.ArtifactAttachment, error) {
	file, err := d.delivery.SendExisting(ctx, runID, nodeID, id, revision, caption)
	return LegacyAttachment(file), err
}

func LegacyAttachment(file api.Attachment) models.ArtifactAttachment {
	return models.ArtifactAttachment{
		ArtifactID: file.ArtifactID, Revision: file.Revision, Name: file.Name, Kind: models.ArtifactKind(file.Kind),
		MimeType: file.MimeType, SizeBytes: file.SizeBytes, Caption: file.Caption,
	}
}
