package resident

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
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

func TestMaintenanceAfterReleasedLaunch(t *testing.T) {
	svc := newSandboxService(t, newTestDB(t), &dockerState{failRun: true})
	ctx := t.Context()
	first, err := svc.ProjectSandbox(ctx, "alice", "failed", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.WaitReady(ctx, first.ID, nil); err == nil {
		t.Fatal("expected launch failure")
	}
	svc.RecoverProjectSandboxes(ctx)
	svc.ReconcileOnStartup(ctx)
	row, err := svc.Get(first.ID)
	if err != nil || row.Status != sandboxstate.SandboxStatusError || row.StartState != sandboxstate.SandboxStartReleased {
		t.Fatalf("expected released reservation: %+v, %v", row, err)
	}
	if err := svc.PrepareInstallationMaintenance(ctx); err != nil {
		t.Fatalf("maintenance refused for released reservation: %v", err)
	}
}

func TestMaintenanceWithLiveFailedRestore(t *testing.T) {
	f := newStopFixture(t)
	saved := f.stop(t)
	ctx := t.Context()
	f.sbx.SetProjectValidator(func(context.Context, string, string, worktree.Validator) error {
		return errors.New("missing worktree")
	})
	if err := f.sbx.Wake(ctx, saved.SandboxID); err == nil {
		t.Fatal("expected validation failure")
	}
	row := f.recovery(t)
	status, err := f.sbx.Manager().ProbeStatus(ctx, row.Name)
	if err != nil || status != string(sandboxstate.SandboxObservationRunning) || row.Status != sandboxstate.SandboxStatusError {
		t.Fatalf("expected live guest after failed restore: status=%s, observed=%s, err=%v", row.Status, status, err)
	}
	if err := f.sbx.PrepareInstallationMaintenance(ctx); err == nil {
		t.Fatal("maintenance approved with a running guest")
	}
	if err := f.sbx.CheckInstallationMaintenance(ctx); err == nil {
		t.Fatal("reported safe to stop with a running guest")
	}
}
