// Package artifact publishes file access for references and conversation delivery.
package artifact

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/artifact/internal/app"
)

type Inputs struct {
	DB           *gorm.DB
	MaxFileBytes int64                               `cap:"storage.max-file-bytes"`
	LockSession  func(context.Context, string) error `cap:"conversation.lock-session"`
}

type Outputs struct {
	References api.ReferenceAccess
	Provider   *api.Capabilities
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	if in.DB == nil || in.LockSession == nil {
		return Outputs{}, errors.New("artifact requires storage and a session lock")
	}
	m := New(in.DB, in.MaxFileBytes)
	m.Store.LockSession = in.LockSession
	service := m.API()
	return Outputs{
		References: referenceAccess{ReferenceReader: m.Store, Files: service},
		Provider:   &api.Capabilities{Service: service, Reads: ConversationReads(in.DB), Delivery: m.delivery},
	}, nil
}

func ConversationReads(db *gorm.DB) api.ConversationReads { return app.NewReads(db) }

func (m *Module) delivery(options api.DeliveryOptions) api.Delivery {
	files := m.Store.NewDelivery(options.Open, options.Commit)
	files.CurrentTurn = options.CurrentTurn
	files.Published = options.Published
	return DeliveryOf(files)
}
