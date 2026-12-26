package artifact

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

func TestProviderRequiresSessionOwner(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	sessions := records.NewRecords(db)
	for _, in := range []Inputs{
		{}, {DB: db},
		{DB: db, ArtifactPins: sessions, LockSession: sessions.LockSession},
		{DB: db, ArtifactPins: sessions, ArtifactSessions: sessions.ArtifactSessions},
		{DB: db, LockSession: sessions.LockSession, ArtifactSessions: sessions.ArtifactSessions},
		{ArtifactPins: sessions, LockSession: sessions.LockSession, ArtifactSessions: sessions.ArtifactSessions},
	} {
		if _, err := registry.Register(registry.NewHost(), "artifact", in, Register); err == nil {
			t.Fatal("missing attachment ownership was accepted")
		}
	}
	options := Inputs{DB: db, ArtifactPins: sessions, LockSession: sessions.LockSession, ArtifactSessions: sessions.ArtifactSessions}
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
