package resident

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func TestMaintenanceSavesSharedWorkspaceAndPreservesChats(t *testing.T) {
	f := newStopFixture(t)
	original := f.recovery(t)
	release := f.sbx.AcquireExternalSession(original.ID)
	if err := f.sbx.PrepareInstallationMaintenance(t.Context()); err == nil {
		t.Fatal("active external session ignored")
	}
	release()
	if err := f.sbx.PrepareInstallationMaintenance(t.Context()); err != nil {
		t.Fatal(err)
	}
	saved := f.recovery(t)
	if saved.ID != original.ID || saved.Status != sandboxstate.SandboxStatusStopped || len(saved.RecoveryPoints) != 1 {
		t.Fatalf("missing save %+v", saved)
	}
	if f.row(t).Status != sessionstate.Running {
		t.Fatal("maintenance closed a chat")
	}
	f.resume(t)
	if restored := f.exec.restoredArchives(); len(restored) != 1 || restored[0] != f.exec.archive {
		t.Fatal("workspace not recovered")
	}
}
