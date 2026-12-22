package artifact

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
)

func TestProviderRequiresSessionOwner(t *testing.T) {
	if _, err := registry.Load(Plugin()); err == nil {
		t.Fatal("missing attachment ownership was accepted")
	}
	host := registry.NewHost()
	options := api.Storage{DB: databasetest.TemporarySQLite(t), LockSession: func(context.Context, string) error { return nil }}
	if err := api.Inputs.Provide(host, options); err != nil {
		t.Fatal(err)
	}
	if err := host.Load(Plugin()); err != nil {
		t.Fatal(err)
	}
	refs, ok := api.References.Get(host)
	if !ok || refs == nil {
		t.Fatal("reference access missing")
	}
	provider, ok := api.Provider.Get(host)
	if !ok || provider.Reads == nil || provider.Service == nil || provider.Delivery(api.DeliveryOptions{}) == nil {
		t.Fatal("incomplete attachment provider")
	}
}
