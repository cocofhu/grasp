package resident

import (
	"testing"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func TestStartupPreservesUnownedGuests(t *testing.T) {
	gateway := sandboxtest.New(t)
	for id, owner := range map[string]string{
		"own-orphan": "installation-a",
		"peer":       "installation-b",
		"previous":   "1",
	} {
		gateway.Seed(id)
		gateway.SetLabel(id, "grasp.managed", owner)
	}
	manager := sandbox.NewManager(gateway.Client(), sandbox.ManagerOptions{InstallationID: "installation-a"})
	db := newTestDB(t)
	service := NewSandboxService(db, manager, nil, nil, SandboxOptions{}, ledgertest.Writer(db))
	service.ReconcileOnStartup(t.Context(), nil)
	if !gateway.Has("own-orphan") || !gateway.Has("peer") || !gateway.Has("previous") {
		t.Fatal("startup discarded a guest without project ownership")
	}
}
