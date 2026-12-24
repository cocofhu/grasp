// Package artifact publishes file access for references and conversation delivery.
package artifact

import (
	"context"
	_ "embed"
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/artifact/internal/app"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

//go:embed assets/artifact-upload
var artifactUploadScript string

type Inputs struct {
	DB           *gorm.DB
	MaxFileBytes int64                               `cap:"storage.max-file-bytes"`
	LockSession  func(context.Context, string) error `cap:"conversation.lock-session"`
}

type Outputs struct {
	Service    attachments.Service `cap:"artifact.service"`
	References attachments.ReferenceAccess
	Provider   *attachments.Capabilities
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	if in.DB == nil || in.LockSession == nil {
		return Outputs{}, errors.New("artifact requires storage and a session lock")
	}
	m := New(in.DB, in.MaxFileBytes)
	m.Store.LockSession = in.LockSession
	service := m.API()
	out := Outputs{
		Service:    service,
		References: referenceAccess{ReferenceReader: m.Store, Files: service},
		Provider: &attachments.Capabilities{
			BindWorkspace: BindWorkspace, UploadScript: artifactUploadScript,
			Service: service, Reads: ConversationReads(in.DB), Delivery: m.delivery,
		},
	}
	return out, nil
}

func ConversationReads(db *gorm.DB) attachments.ConversationReads { return app.NewReads(db) }

func (m *Module) delivery(options attachments.DeliveryOptions) attachments.Delivery {
	files := m.Store.NewDelivery(options.Open, options.Commit)
	files.CurrentTurn = options.CurrentTurn
	files.Published = options.Published
	return DeliveryOf(files)
}
