package resident

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestPeerPolicyAtReleaseBoundary(t *testing.T) {
	for _, tc := range []struct {
		name              string
		bulk, reset, late bool
	}{
		{name: "automatic"},
		{name: "automatic with timer reset", reset: true},
		{name: "bulk cleanup", bulk: true},
		{name: "already releasing", late: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStopFixture(t)
			f.fg.Driver = gateway.DriverE2B
			peer := newSandboxService(t, f.db, &dockerState{})
			id := f.recovery(t).ID
			expireModelIdle(t, f.sbx, id)
			reclaim := f.sbx.reclaimWithGuest
			changed := false
			f.sbx.reclaimWithGuest = func(ctx context.Context, target sandboxops.ReclaimTarget, automatic bool) error {
				// Interleave a policy change after the last gateway probe.
				mark := target.MarkReleasing
				target.MarkReleasing = func() error {
					changed = true
					return markWithPeerPolicy(t, peer, id, mark, tc.late, tc.reset)
				}
				return reclaim(ctx, target, automatic)
			}
			if tc.bulk {
				result, err := f.sbx.CleanupIdle(t.Context(), "alice")
				if err != nil || result != (sandboxapi.CleanupResult{Skipped: 1}) {
					t.Fatalf("cleanup: %+v %v", result, err)
				}
			} else {
				f.sbx.idleSweep.Sweep(t.Context())
			}
			want := sandboxstate.SandboxStatusRunning
			if tc.late {
				want = sandboxstate.SandboxStatusStopped
			}
			row := f.recovery(t)
			if !changed || row.Status != want || row.KeepAlive != (!tc.reset && !tc.late) || row.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset {
				t.Fatalf("changed=%t status=%s keepAlive=%t phase=%s", changed, row.Status, row.KeepAlive, row.RecoveryPhase)
			}
		})
	}
}

func markWithPeerPolicy(t *testing.T, peer *Service, id uint, mark func() error, late, reset bool) error {
	t.Helper()
	if late {
		if err := mark(); err != nil {
			return err
		}
		if err := peer.SetKeepAlive(t.Context(), id, true); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
			t.Fatalf("late keep-alive: %v", err)
		}
		return nil
	}
	if err := peer.SetKeepAlive(t.Context(), id, true); err != nil {
		t.Fatal(err)
	}
	if reset {
		if err := peer.SetKeepAlive(t.Context(), id, false); err != nil {
			t.Fatal(err)
		}
	}
	return mark()
}

func TestExpiredIDELeasesRestartIdleIntervalOnce(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = gateway.DriverE2B
	peer := newSandboxService(t, f.db, &dockerState{})
	peer.mgr = f.sbx.mgr
	peer.SetIdleTTL(5 * time.Minute)
	id := f.recovery(t).ID
	old := expireModelIdle(t, peer, id)
	last := time.Now().UTC().Add(-time.Minute)
	// Two gateways stopped renewing without a release callback.
	row := sandboxschema.Sandbox{ID: id, WorkspaceLeases: sandboxrecord.WorkspaceLeases{
		External: map[string]time.Time{"first": last.Add(-time.Minute), "last": last},
	}}
	if err := f.db.Model(&row).Select("workspace_leases").UpdateColumns(&row).Error; err != nil {
		t.Fatal(err)
	}
	peer.idleSweep.Sweep(t.Context())
	check := func() {
		t.Helper()
		got, err := peer.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != sandboxstate.SandboxStatusRunning || len(got.WorkspaceLeases.External) != 0 || !got.WorkspaceLeases.ExternalEnded.Equal(last) {
			t.Fatalf("status=%s leases=%+v", got.Status, got.WorkspaceLeases)
		}
		if !peer.modelIdleSince(got).Equal(old) || !peer.idleDue(got, last.Add(peer.IdleTTL())) {
			t.Fatal("expiry changed model activity or extended the new idle interval")
		}
	}
	check()
	// A late release must persist the deadline rather than the cleanup time.
	if err := sandboxrecords.NewRecords(f.db).ReleaseWorkspace(t.Context(), id, "last"); err != nil {
		t.Fatal(err)
	}
	check()
}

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
	f.stop(t)
	name := f.recovery(t).Name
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
	err := a.EnsureRunningByName(t.Context(), name)
	if !observed {
		t.Fatal("no verification")
	}
	if errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		t.Errorf("no-op cleanup interfered with recovery: %v", err)
	} else if err != nil {
		t.Fatal(err)
	}
}

func TestLateIDECleanupUsesTheSameDeadlineOnBothControllers(t *testing.T) {
	f := newStopFixture(t)
	local := f.sbx
	id := f.recovery(t).ID
	local.SetIdleTTL(5 * time.Minute)
	expireModelIdle(t, local, id)
	// Use a long renewal period so the test can advance the stored deadline
	// without racing a heartbeat. The cleanup still uses the real lease owner.
	release, err := local.holdExternalSession(t.Context(), id, sandboxrecords.NewRecords(f.db), nil, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	row := f.recovery(t)
	if len(row.WorkspaceLeases.External) != 1 {
		t.Fatal("missing external lease")
	}
	deadline := time.Now().UTC().Add(-time.Minute)
	for owner := range row.WorkspaceLeases.External {
		row.WorkspaceLeases.External[owner] = deadline
	}
	if err := f.db.Model(row).Select("workspace_leases").UpdateColumns(row).Error; err != nil {
		t.Fatal(err)
	}
	release()
	peer := newSandboxService(t, f.db, &dockerState{})
	for _, controller := range []*Service{peer, local} {
		got, err := controller.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if since := controller.reclaimIdleSince(got); !since.Equal(deadline) {
			t.Fatalf("idle interval started at %v, want lease expiry %v", since, deadline)
		}
	}
}
