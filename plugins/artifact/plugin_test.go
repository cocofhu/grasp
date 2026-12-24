package artifact

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

func TestProviderRequiresSessionOwner(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	for _, in := range []Inputs{{}, {DB: db}} {
		if _, err := registry.Register(registry.NewHost(), "artifact", in, Register); err == nil {
			t.Fatal("missing attachment ownership was accepted")
		}
	}
	options := Inputs{DB: db, LockSession: func(context.Context, string) error { return nil }}
	out, err := registry.Register(registry.NewHost(), "artifact", options, Register)
	if err != nil {
		t.Fatal(err)
	}
	if out.References == nil {
		t.Fatal("reference access missing")
	}
	provider := out.Provider
	if provider == nil || provider.BindWorkspace == nil || provider.Reads == nil || provider.Service == nil || provider.Delivery(attachments.DeliveryOptions{}) == nil {
		t.Fatal("incomplete attachment provider")
	}
}
