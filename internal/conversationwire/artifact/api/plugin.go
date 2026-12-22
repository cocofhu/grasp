package api

import (
	"context"
	"io"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/kernel/registry"
)

// Storage connects the provider to session ownership without requiring
// the conversation implementation to know how artifact revisions are stored.
type Storage struct {
	DB           *gorm.DB
	MaxFileBytes int64
	LockSession  func(context.Context, string) error
}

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

var Inputs = registry.NewSlot[Storage]("attachment storage")
var Provider = registry.NewSlot[Capabilities]("attachments")
