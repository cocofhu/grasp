package artifact

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/internal/app"
	"github.com/cocofhu/grasp/internal/models"
)

type deliveryAdapter struct {
	service *app.ArtifactDeliveryService
}

// DeliveryOf maps session delivery results to the public contract.
func DeliveryOf(service *app.ArtifactDeliveryService) api.Delivery {
	return deliveryAdapter{service: service}
}

func (d deliveryAdapter) Import(ctx context.Context, sessionID, path, name string) (api.Attachment, error) {
	file, err := d.service.Import(ctx, sessionID, path, name)
	return app.ToAttachment(file), err
}

func (d deliveryAdapter) SendFile(ctx context.Context, sessionID, path, name, caption string) (api.Attachment, error) {
	file, err := d.service.SendFile(ctx, sessionID, path, name, caption)
	return app.ToAttachment(file), err
}

func (d deliveryAdapter) SendExisting(ctx context.Context, sessionID, id string, revision int, caption string) (api.Attachment, error) {
	file, err := d.service.SendExisting(ctx, sessionID, id, revision, caption)
	return app.ToAttachment(file), err
}

func ToMessageAttachment(file api.Attachment) models.ArtifactAttachment {
	return models.ArtifactAttachment{
		ArtifactID: file.ArtifactID, Revision: file.Revision, Name: file.Name, Kind: models.ArtifactKind(file.Kind),
		MimeType: file.MimeType, SizeBytes: file.SizeBytes, Caption: file.Caption,
	}
}
