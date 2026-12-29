package resident

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// Run recovery cleanup between reserving the last slot and starting the guest.
func TestRecoverySweepPreservesRemoteReservation(t *testing.T) {
	ctx := t.Context()
	f := newStopFixture(t)
	a := f.sbx
	b := newSandboxService(t, f.db, &dockerState{})
	b.mgr = a.mgr
	b.SetBackupStore(f.store)
	a.SetMaxSandboxes(1)
	b.SetMaxSandboxes(1)
	row := f.stop(t)
	var checked bool
	resume := a.resumeGuest
	a.resumeGuest = func(ctx context.Context, target sandboxops.ResumeTarget, prepare func() (gateway.Spec, error)) (*gateway.Sandbox, bool, error) {
		reserve := target.Reserve
		target.Reserve = func() (func(bool), error) {
			release, err := reserve()
			if err != nil {
				return release, err
			}
			b.RetryRecoveryCleanup(ctx)
			if f.recovery(t).Status != sandboxstate.SandboxStatusResuming {
				t.Error("sweeper released a live reservation")
			}
			_, unpin, err := b.AcquireProject(ctx, "alice", "project2", nil)
			if err == nil {
				unpin()
			}
			if !errors.Is(err, sandboxapi.ErrCapacity) {
				t.Errorf("expected capacity rejection, got %v", err)
			}
			checked = true
			return release, nil
		}
		return resume(ctx, target, prepare)
	}
	if err := a.Wake(ctx, row.SandboxID); err != nil {
		t.Fatal(err)
	}
	caps, err := a.Capacity()
	if err != nil {
		t.Fatal(err)
	}
	inventory := a.mgr.ManagedInventory(ctx)
	live, err := inventory.Guests, inventory.Err()
	if err != nil {
		t.Fatal(err)
	}
	if !checked || caps.Used != 1 || caps.Limit != 1 || len(live) != 1 || live[0].Status != sandboxstate.SandboxGatewayRunning {
		t.Fatalf("reservation checked=%v capacity=%+v guests=%+v", checked, caps, live)
	}
}

// Use the same hold as DialSSH and simulate an idle E2B guest.
func TestRemoteExternalSessionsProtectAutomaticReclaim(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	a := f.sbx
	b := newSandboxService(t, f.db, &dockerState{})
	b.mgr = a.mgr
	id := f.recovery(t).ID
	ctx := t.Context()
	old := expireModelIdle(t, b, id)
	release, err := a.acquireExternalSession(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	b.idleSweep.Sweep(ctx)
	if row := f.recovery(t); row.Status != sandboxstate.SandboxStatusRunning || row.WorkspaceLeases.ExternalCount(time.Now()) != 1 {
		t.Fatal("remote idle sweep ignored an open IDE connection")
	}
	release()
	b.idleSweep.Sweep(ctx)
	row := residentRecord(f.recovery(t))
	if row.Status != sandboxstate.SandboxStatusRunning || !b.reclaimIdleSince(row).After(old) || !b.modelIdleSince(row).Equal(old) {
		t.Fatal("disconnect must restart the shared idle countdown without changing model activity")
	}
	again, err := a.acquireExternalSession(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer again()
	b.SetBackupStore(f.store)
	if err := b.Stop(ctx, id); err != nil {
		t.Fatalf("manual stop with an IDE open: %v", err)
	}
	if f.recovery(t).Status != sandboxstate.SandboxStatusStopped {
		t.Fatal("manual stop did not release the guest")
	}
	if release, err := a.acquireExternalSession(ctx, id); err == nil {
		release()
		t.Fatal("registered an external session on a stopped guest")
	}
}

func TestFileArchiveRequiresDisconnectedSSHOnEveryController(t *testing.T) {
	f := newStopFixture(t)
	peer := newSandboxService(t, f.db, &dockerState{})
	peer.mgr = f.sbx.mgr
	peer.SetBackupStore(f.store)
	id := f.recovery(t).ID
	release, err := f.sbx.acquireExternalSession(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := peer.Stop(t.Context(), id); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		t.Fatalf("expected a busy workspace with a remote IDE, got %v", err)
	}
	if row := f.recovery(t); row.Status != sandboxstate.SandboxStatusRunning || len(row.RecoveryPoints) != 0 || f.exec.archives != 0 {
		t.Fatal("started a file backup while a remote IDE could still write")
	}
	release()
	if err := peer.Stop(t.Context(), id); err != nil {
		t.Fatalf("stop after disconnect: %v", err)
	}
	if f.recovery(t).Status != sandboxstate.SandboxStatusStopped || f.exec.archives != 1 {
		t.Fatal("stop did not archive exactly once")
	}
}
