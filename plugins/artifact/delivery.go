package artifact

import (
	"context"

	"github.com/cocofhu/grasp/plugins/artifact/internal/app"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

type deliveryAdapter struct {
	service *app.ArtifactDeliveryService
}

// DeliveryOf maps session delivery results to the public contract.
func DeliveryOf(service *app.ArtifactDeliveryService) attachments.Delivery {
	return deliveryAdapter{service: service}
}

func (d deliveryAdapter) Import(ctx context.Context, sessionID, path, name string) (attachments.Attachment, error) {
	file, err := d.service.Import(ctx, sessionID, path, name)
	return app.ToAttachment(file), err
}

func (d deliveryAdapter) SendFile(ctx context.Context, sessionID, path, name, caption string) (attachments.Attachment, error) {
	file, err := d.service.SendFile(ctx, sessionID, path, name, caption)
	return app.ToAttachment(file), err
}

func (d deliveryAdapter) SendExisting(ctx context.Context, sessionID, id string, revision int, caption string) (attachments.Attachment, error) {
	file, err := d.service.SendExisting(ctx, sessionID, id, revision, caption)
	return app.ToAttachment(file), err
}
