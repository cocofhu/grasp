package resident

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
	storageconfig "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestReclaimDuringRemoteProjectUse(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db := newTestDB(t)
	ds := &dockerState{}
	a := newSandboxService(t, db, ds)
	b := newSandboxService(t, db, &dockerState{})
	b.mgr = a.mgr
	installRecoveryStorage(t, a, ds.fg)
	client, unpin, err := b.AcquireProject(ctx, "alice", "shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer unpin()
	row, err := a.ProjectSandbox(ctx, "alice", "shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Reclaim(ctx, row.ID) == nil || a.Destroy(ctx, row.ID) == nil {
		t.Fatal("controller released another controller's active project")
	}
	if live, err := a.mgr.ProbeStatus(ctx, row.Name); err != nil || live != string(sandboxstate.SandboxObservationRunning) {
		t.Fatalf("pinned guest %s: %v", live, err)
	}
	unpin()
	if _, err := client.PrepareWorktree(ctx, worktree.CheckoutInput{}); err != context.Canceled {
		t.Fatal("released client issued a checkout", err)
	}

	// Try to enter during the gap between the last activity probe and Stop.
	reclaim := a.reclaimWithGuest
	var attempted bool
	a.reclaimWithGuest = func(ctx context.Context, target sandboxops.ReclaimTarget, automatic bool) error {
		mark := target.MarkReleasing
		target.MarkReleasing = func() error {
			attempted = true
			if _, release, err := b.AcquireProject(ctx, "alice", "shop", nil); err == nil {
				release()
				t.Fatal("second controller admitted a project during release")
			}
			if b.Wake(ctx, row.ID) == nil {
				t.Fatal("treated an active save as interrupted")
			}
			return mark()
		}
		return reclaim(ctx, target, automatic)
	}
	if err := a.Reclaim(ctx, row.ID); err != nil || !attempted {
		t.Fatalf("reclaim after last use: attempted=%t err=%v", attempted, err)
	}
	got, err := a.Get(row.ID)
	if err != nil || got.Status != sandboxstate.SandboxStatusStopped || got.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset {
		t.Fatalf("release did not complete: %+v %v", got, err)
	}
}

func TestWorkspaceLeaseOwnership(t *testing.T) {
	for _, driver := range []storageconfig.DatabaseDriver{databasetest.SQLiteDriver, storageconfig.DatabaseDriverPostgres, storageconfig.DatabaseDriverMySQL} {
		t.Run(string(driver), func(t *testing.T) {
			cfg := storageconfig.DatabaseConfig{Driver: driver}
			switch driver {
			case databasetest.SQLiteDriver:
				cfg.Connector = databasetest.SQLite(filepath.Join(t.TempDir(), "lease.db")).Connector
			case storageconfig.DatabaseDriverMySQL:
				cfg.DSN = databasetest.MySQLDSN(t)
			case storageconfig.DatabaseDriverPostgres:
				cfg.DSN = databasetest.PostgresDSN(t)
			}
			root := filepath.Join(t.TempDir(), "payloads")
			open := func() sandboxrecords.Records {
				db, err := databasetest.OpenWithFiles(cfg, root)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = database.Close(db) })
				return sandboxrecords.NewRecords(db)
			}
			checkWorkspaceLeaseOwnership(t, open(), open())
		})
	}
}

func checkWorkspaceLeaseOwnership(t *testing.T, a, b sandboxrecords.Records) {
	t.Helper()
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	row := &sandboxrecord.Resident{Name: "shared", ProjectOwner: "alice", ProjectID: "shared", Status: sandboxstate.SandboxStatusRunning}
	must(a.InsertAdmitted(ctx, row))
	id := row.ID
	must(a.AcquireExternal(ctx, id, "lost", -time.Minute))
	if b.RenewWorkspace(ctx, id, "lost", workspaceLease) == nil {
		t.Fatal("renewed an expired connection")
	}
	must(a.AcquireExternal(ctx, id, "ide1", workspaceLease))
	must(b.AcquireExternal(ctx, id, "ide2", workspaceLease))
	must(b.RenewWorkspace(ctx, id, "ide2", workspaceLease))
	must(a.ReleaseWorkspace(ctx, id, "ide1"))
	current, err := b.Get(id)
	must(err)
	if current.WorkspaceLeases.ExternalCount(time.Now()) != 1 || !current.WorkspaceLeases.ExternalEnded.IsZero() {
		t.Fatal("incorrect shared connection lifetime")
	}
	must(b.ReleaseWorkspace(ctx, id, "ide2"))
	current, err = a.Get(id)
	must(err)
	if current.WorkspaceLeases.ExternalCount(time.Now()) != 0 || current.WorkspaceLeases.ExternalEnded.IsZero() {
		t.Fatal("last disconnect was not shared")
	}
	must(a.AcquireWorkspace(ctx, id, "one", false, workspaceLease))
	must(b.AcquireWorkspace(ctx, id, "two", false, workspaceLease))
	must(a.RenewWorkspace(ctx, id, "one", workspaceLease))
	must(b.ReleaseWorkspace(ctx, id, "two"))
	if b.AcquireWorkspace(ctx, id, "save", true, workspaceLease) == nil {
		t.Fatal("lost the other reader")
	}
	must(a.ReleaseWorkspace(ctx, id, "one"))
	// A crashed writer expires. Its late heartbeat, cleanup and conditional
	// updates must leave the next writer's lease and state intact.
	must(a.AcquireWorkspace(ctx, id, "expired", true, -time.Minute))
	must(b.AcquireWorkspace(ctx, id, "save", true, workspaceLease))
	must(b.RenewWorkspace(ctx, id, "save", workspaceLease))
	if a.AcquireExternal(ctx, id, "late", workspaceLease) == nil {
		t.Fatal("opened an IDE under a writer")
	}
	if _, err := a.ReservationStatus(ctx, id, "expired"); err == nil {
		t.Fatal("stale recovery could reserve a slot")
	}
	if a.RecordResumed(id, "expired", sandboxapi.ResidentServices{}, "", time.Now()) == nil ||
		a.RecordResumeFailure(id, "expired", "stopped", "late") == nil ||
		a.ReleaseOwnedRecovery(id, "expired") == nil ||
		a.ReconcileRecovery(id, "expired", sandboxstate.SandboxStatusRunning, sandboxstate.SandboxRecoveryKindFiles, "stopped", "late") == nil {
		t.Fatal("expired owner changed a newer recovery")
	}
	if a.RenewWorkspace(ctx, id, "expired", workspaceLease) == nil {
		t.Fatal("revived expired owner")
	}
	must(a.ReleaseWorkspace(ctx, id, "expired"))
	if a.AcquireWorkspace(ctx, id, "reader", false, workspaceLease) == nil {
		t.Fatal("stale unlock removed successor")
	}
	if b.MarkReleasing(row, "save", false) == nil || b.StopAfterSave(id, "save", sandboxstate.SandboxRecoveryKindFiles, time.Now()) == nil {
		t.Fatal("accepted a transition without a save")
	}
	must(b.BeginSave(id, "save", sandboxstate.SandboxRecoveryKindFiles))
	points := []sandboxrecord.RecoveryPoint{{Key: "new", Deleting: true}}
	must(b.SaveRecoveryPoints(id, "save", points))
	if a.SaveRecoveryPoints(id, "expired", nil) == nil || a.RecordReclaimFailure(id, "expired", sandboxstate.SandboxRecoveryPhaseArchiving, "running", "late") == nil {
		t.Fatal("stale writer could change the current save")
	}
	if a.MarkReleasing(row, "expired", false) == nil {
		t.Fatal("stale writer could stop the guest")
	}
	points[0].Deleting = false
	row.RecoveryPoints = points
	checkIdleReleasePolicy(t, a, b, row)
	if a.ResumeGuestAfterInterruptedSave(id, "save") == nil ||
		a.RecordReclaimFailure(id, "save", sandboxstate.SandboxRecoveryPhaseReleasing, "running", "late") == nil ||
		a.RecordResumeFailure(id, "save", "stopped", "late") == nil ||
		a.ReconcileRecovery(id, "save", sandboxstate.SandboxStatusSaving, sandboxstate.SandboxRecoveryKindFiles, "running", "late") == nil ||
		a.RecordResumed(id, "save", sandboxapi.ResidentServices{}, "", time.Now()) == nil {
		t.Fatal("reopened a guest after release began")
	}
	if a.StopAfterSave(id, "expired", sandboxstate.SandboxRecoveryKindFiles, time.Now()) == nil {
		t.Fatal("stale writer could finalize a newer save")
	}
	must(b.StopAfterSave(id, "save", sandboxstate.SandboxRecoveryKindFiles, time.Now()))
	must(b.ReleaseWorkspace(ctx, id, "save"))
}

// Exercise the conditional release update with each driver's timestamp precision.
func checkIdleReleasePolicy(t *testing.T, a, b sandboxrecords.Records, row *sandboxrecord.Resident) {
	t.Helper()
	for _, on := range []bool{true, false} {
		if err := a.SetKeepAlive(t.Context(), row.ID, on, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := b.MarkReleasing(row, "save", true); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
			t.Fatalf("stale release with keep-alive=%t: %v", on, err)
		}
	}
	fresh, err := b.Get(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	fresh.RecoveryPoints = row.RecoveryPoints
	if err := b.MarkReleasing(fresh, "save", true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetKeepAlive(t.Context(), row.ID, true, time.Now()); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		t.Fatalf("changed policy after release: %v", err)
	}
}
