package artifact

import (
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/artifact/internal/app"
)

type feature struct{}

func Plugin() registry.Plugin { return feature{} }
func (feature) Name() string  { return "artifact" }
func (feature) Register(host *registry.Host) error {
	in, ok := api.Inputs.Get(host)
	if !ok || in.DB == nil || in.LockSession == nil {
		return errors.New("artifact requires storage and a session lock")
	}
	m := New(in.DB, in.MaxFileBytes)
	m.Store.LockSession = in.LockSession
	service := m.API()
	if err := api.References.Provide(host, referenceAccess{ReferenceReader: m.Store, Files: service}); err != nil {
		return err
	}
	return api.Provider.Provide(host, api.Capabilities{Service: service, Reads: ConversationReads(in.DB), Delivery: m.delivery})
}

func ConversationReads(db *gorm.DB) api.ConversationReads { return app.NewReads(db) }

func (m *Module) delivery(options api.DeliveryOptions) api.Delivery {
	files := m.Store.NewDelivery(options.Open, options.Commit)
	files.CurrentTurn = options.CurrentTurn
	files.Published = options.Published
	return DeliveryOf(files)
}
