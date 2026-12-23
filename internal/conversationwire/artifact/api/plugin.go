package api

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/kernel/registry"
)

type DeliveryOptions struct {
	Open        func(context.Context, string, string) (io.ReadCloser, string, error)
	Commit      DeliveryCommitter
	CurrentTurn func(string) (Turn, error)
	Published   func(Turn, models.ArtifactAttachment)
}

type Capabilities struct {
	Service  Service
	Reads    ConversationReads
	Delivery func(DeliveryOptions) Delivery
}

var Provider = registry.NewSlot[Capabilities]("attachments")
