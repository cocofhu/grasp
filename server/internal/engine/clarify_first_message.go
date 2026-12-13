package engine

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/models"
)

// normalizeFirstMessage trims the opening message and externalizes its inline
// image data. A blank message (no text, no images, no references) collapses to
// nil so nothing is persisted or delivered.
func normalizeFirstMessage(ctx context.Context, store blob.Store, msg *models.CompositeText) (*models.CompositeText, error) {
	if firstMessageBlank(msg) {
		return nil, nil
	}
	images, err := blob.IngestPromptImages(ctx, store, msg.Images)
	if err != nil {
		return nil, err
	}
	refs := append([]models.MessageReference(nil), msg.References...)
	user := msg.ReferenceUser
	if user == "" {
		user = referencesSender(refs)
	}
	return &models.CompositeText{Text: strings.TrimSpace(msg.Text), Images: images, References: refs, ReferenceUser: user}, nil
}

func firstMessageBlank(msg *models.CompositeText) bool {
	return msg == nil || (strings.TrimSpace(msg.Text) == "" && len(msg.Images) == 0 && len(msg.References) == 0)
}

// referencesSender is the user the references were validated for; every
// reference of one turn shares it.
func referencesSender(refs []models.MessageReference) string {
	for _, r := range refs {
		if r.UserID != "" {
			return r.UserID
		}
	}
	return ""
}
