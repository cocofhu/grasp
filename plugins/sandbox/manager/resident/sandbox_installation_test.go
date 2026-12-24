package resident

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func TestStartupPreservesUnownedGuests(t *testing.T) {
	testGateway := sandboxtest.New(t)
	for id, owner := range map[string]string{
		"own-orphan": "installation-a",
		"peer":       "installation-b",
		"previous":   "1",
	} {
		testGateway.Seed(id)
		testGateway.SetLabel(id, "grasp.managed", owner)
	}
	manager := gateway.NewManager(testGateway.Client(), gateway.ManagerOptions{InstallationID: "installation-a"})
	db := newTestDB(t)
	service := NewSandboxService(sandboxtest.ResidentStores(db), manager, nil, nil, SandboxOptions{}, ledgertest.Writer(db))
	service.ReconcileOnStartup(t.Context())
	if !testGateway.Has("own-orphan") || !testGateway.Has("peer") || !testGateway.Has("previous") {
		t.Fatal("startup discarded a guest without project ownership")
	}
}
