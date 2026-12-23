package resident

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func TestCleanupRechecksLateSSHRegistration(t *testing.T) {
	f := newStopFixture(t)
	a := f.sbx
	b := newSandboxService(t, f.db, &dockerState{})
	b.mgr = a.mgr
	b.SetBackupStore(f.store)
	ctx := t.Context()
	sweep := b.idleSweep.(sandboxops.IdleSweeper)
	orig := sweep.ReclaimLocked
	// Schedule A between B's first eligibility check and its acquisition of the shared writer.
	sweep.ReclaimLocked = func(ctx context.Context, id uint, automatic bool) error {
		release := a.AcquireExternalSession(id)
		if release == nil {
			t.Fatal("failed to register SSH session")
		}
		t.Cleanup(release)
		return orig(ctx, id, automatic)
	}
	b.idleSweep = sweep
	result, err := b.CleanupIdle(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	row := f.recovery(t)
	t.Logf("CleanupIdle=%+v guest status=%s external sessions=%d", result, row.Status, a.ExternalSessions(row.ID))
	if result.Skipped != 1 || result.Stopped != 0 || row.Status != sandboxstate.SandboxStatusRunning {
		t.Error("bulk idle cleanup stopped a guest with an active SSH lease")
	}
}

func TestSweepDuringArchiveVerificationDoesNotChangeRevision(t *testing.T) {
	f := newStopFixture(t)
	a := f.sbx
	b := newSandboxService(t, f.db, &dockerState{})
	b.mgr = a.mgr
	b.SetBackupStore(f.store)
	row := f.stop(t)
	orig := a.resumeGuest
	var observed bool
	a.resumeGuest = func(ctx context.Context, target sandboxops.ResumeTarget, prepare func() (gateway.Spec, error)) (*gateway.Sandbox, bool, error) {
		latest := target.LatestPoint
		target.LatestPoint = func() (sandboxops.ResumePoint, bool) {
			point, ok := latest()
			verify := point.Verify
			point.Verify = func(ctx context.Context) error {
				before := f.recovery(t)
				b.RetryRecoveryCleanup(ctx)
				after := f.recovery(t)
				observed = true
				if !after.UpdatedAt.Equal(before.UpdatedAt) || !reflect.DeepEqual(before.RecoveryPoints, after.RecoveryPoints) {
					t.Error("no-op sweep changed the archive revision")
				}
				t.Logf("unchanged recovery points=%t, UpdatedAt changed=%t", reflect.DeepEqual(before.RecoveryPoints, after.RecoveryPoints), !after.UpdatedAt.Equal(before.UpdatedAt))
				return verify(ctx)
			}
			return point, ok
		}
		return orig(ctx, target, prepare)
	}
	_, _, err := a.EnsureRunning(t.Context(), row.SandboxID)
	if !observed {
		t.Fatal("no verification")
	}
	if errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		t.Errorf("no-op cleanup interfered with recovery: %v", err)
	} else if err != nil {
		t.Fatal(err)
	}
}
