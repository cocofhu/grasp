package resident

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

func TestProjectTakeoverDuringInitialHandshake(t *testing.T) {
	db := newTestDB(t)
	svc := newSandboxService(t, db, &dockerState{})
	row := sandboxrecord.Resident{Name: "reservation", ProjectID: "shop", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusCreating, Token: "token", StartState: sandboxstate.SandboxStartAllocating}
	if err := svc.createSandboxRow(&row); err != nil {
		t.Fatal(err)
	}
	records := sandboxrecords.NewRecords(db)
	var adopted string
	svc.conversationBridgeReady = func(ctx context.Context, sb *gateway.Sandbox) error {
		if err := db.Model(&sandboxschema.Sandbox{}).Where("id = ?", row.ID).UpdateColumn("updated_at", time.Now().Add(-time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
		if err := records.ExpireStartLeases(ctx, sandboxops.ProjectStartLease); err != nil {
			t.Fatal(err)
		}
		changed, err := records.CompleteStart(row.ID, row.Name, sb.ID, sandboxapi.ResidentServices{ACP: true}, "", time.Now())
		if err != nil || !changed {
			t.Fatalf("adoption: %v %v", changed, err)
		}
		adopted = sb.ID
		return errors.New("old controller timed out")
	}
	svc.startProject(row, "")
	inventory := svc.Manager().ManagedInventory(t.Context())
	guests, err := inventory.Guests, inventory.Err()
	if err != nil || adopted == "" || len(guests) != 1 || guests[0].ID != adopted {
		t.Fatalf("lost adopted guest %q: %v %v", adopted, guests, err)
	}
}

// Expire just the observed lease. The peer shares the DB, archive and
// gateway but has independent process-local locks.
func takeOverProject(t *testing.T, f *stopFixture) *Service {
	t.Helper()
	row := f.recovery(t)
	leases := row.WorkspaceLeases
	owner := leases.Writer
	for key := range leases.Users {
		owner = key
	}
	if owner == "" {
		t.Fatal("operation has no lease")
	}
	if err := sandboxrecords.NewRecords(f.db).ReleaseWorkspace(t.Context(), row.ID, owner); err != nil {
		t.Fatal(err)
	}
	peer := newSandboxService(t, f.db, &dockerState{})
	peer.mgr = f.sbx.mgr
	peer.SetBackupStore(f.store)
	return peer
}

func TestProjectTakeoverBeforeSnapshotStop(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	row := f.recovery(t)
	stops := 0
	f.fg.OnStop = func() { stops++ }
	reclaim := f.sbx.reclaimWithGuest
	f.sbx.reclaimWithGuest = func(ctx context.Context, target sandboxops.ReclaimTarget, automatic bool) error {
		stop := target.Release.Stop
		target.Release.Stop = func(ctx context.Context, keep int) error {
			peer := takeOverProject(t, f)
			peer.RetryRecoveryCleanup(t.Context())
			if err := peer.Wake(t.Context(), row.ID); err != nil {
				t.Fatal(err)
			}
			return stop(ctx, keep)
		}
		return reclaim(ctx, target, automatic)
	}
	err := f.sbx.Stop(t.Context(), row.ID)
	if err == nil || stops != 1 || f.recovery(t).Status != sandboxstate.SandboxStatusRunning || f.sbx.mgr.Status(t.Context(), row.Name) != "running" {
		t.Fatalf("old stop reached resumed guest: stops=%d err=%v", stops, err)
	}
}

type takeoverArchive struct {
	objectstore.Store
	opens     int
	onRestore func()
}

func (a *takeoverArchive) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	a.opens++
	if a.opens == 2 {
		a.onRestore()
	}
	return a.Store.Open(ctx, key)
}

func TestProjectTakeoverDuringRestore(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	store := &takeoverArchive{Store: f.store, onRestore: func() {
		peer := takeOverProject(t, f)
		if err := peer.Wake(t.Context(), row.ID); err != nil {
			t.Fatal(err)
		}
	}}
	f.sbx.SetBackupStore(store)
	_, _, err := f.sbx.EnsureRunning(t.Context(), row.ID)
	if err == nil || store.opens != 2 || len(f.exec.restoredArchives()) != 1 || f.recovery(t).Status != sandboxstate.SandboxStatusRunning {
		t.Fatalf("stale extraction after takeover: opens=%d restores=%d err=%v", store.opens, len(f.exec.restoredArchives()), err)
	}
}

func TestProjectTakeoverDuringReadiness(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	f.sbx.conversationBridgeReady = func(context.Context, *gateway.Sandbox) error {
		peer := takeOverProject(t, f)
		if err := peer.Stop(t.Context(), row.ID); err != nil {
			t.Fatal(err)
		}
		return nil
	}
	if err := f.sbx.Wake(t.Context(), row.ID); err == nil || f.recovery(t).Status != sandboxstate.SandboxStatusStopped {
		t.Fatal("late handshake reported a stopped project as ready")
	}
}

func TestProjectTakeoverMissingSnapshot(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	f.stop(t)
	row := f.recovery(t)
	if err := sandboxrecords.NewRecords(f.db).ReserveRecovery(row.ID); err != nil {
		t.Fatal(err)
	}
	f.fg.SetStatus(row.Name, "not_found")
	f.fg.FailStatus = true
	f.sbx.RetryRecoveryCleanup(t.Context())
	if f.recovery(t).Status != sandboxstate.SandboxStatusResuming {
		t.Fatal("gateway outage freed a reservation")
	}
	f.fg.FailStatus = false
	f.sbx.RetryRecoveryCleanup(t.Context())
	capacity, err := f.sbx.Capacity()
	if err != nil || capacity.Used != 0 || f.recovery(t).Status != sandboxstate.SandboxStatusStopped {
		t.Fatalf("missing snapshot still occupies capacity: %+v %v", capacity, err)
	}
}

func TestProjectTakeoverRejectsOlderRequests(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	old, err := f.sbx.Get(f.recovery(t).ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.Wake(t.Context(), old.ID); err != nil {
		t.Fatal(err)
	}
	live, err := f.sbx.Get(old.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.stop(t)
	starts := 0
	f.fg.OnStart = func(gateway.GWStartOptions) { starts++ }
	if _, _, err := f.sbx.ensureObserved(t.Context(), old); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) || starts != 0 {
		t.Fatalf("queued request woke a newer stop: %d %v", starts, err)
	}
	if err := f.sbx.Wake(t.Context(), old.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.reclaimWorkspace(t.Context(), old.ID, reclaimRequest{observed: live}); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) || f.recovery(t).Status != sandboxstate.SandboxStatusRunning {
		t.Fatalf("old stop acquired a new guest: %v", err)
	}
}

func TestProjectTakeoverRetriesOnlyRejectedGuest(t *testing.T) {
	db := newTestDB(t)
	state := &dockerState{}
	svc := newSandboxService(t, db, state)
	row := sandboxrecord.Resident{Name: "failed", ProjectID: "shop", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusCreating, Token: "token", StartState: sandboxstate.SandboxStartAllocating}
	if err := svc.createSandboxRow(&row); err != nil {
		t.Fatal(err)
	}
	state.fg.FailDelete = true
	svc.conversationBridgeReady = func(context.Context, *gateway.Sandbox) error { return errors.New("offline") }
	svc.startProject(row, "")
	failed, err := svc.Get(row.ID)
	if err != nil || failed.StartState != sandboxstate.SandboxStartDiscarding || failed.Name == row.Name || !state.fg.Has(failed.Name) {
		t.Fatalf("lost cleanup intent: %v", err)
	}
	if _, err := svc.ProjectSandbox(t.Context(), "alice", "shop", nil); err == nil {
		t.Fatal("failed release admitted a replacement")
	}
	if usage, err := svc.Capacity(); err != nil || usage.Used != 1 {
		t.Fatal("unacknowledged delete freed capacity")
	}
	state.fg.FailDelete = false
	svc.RecoverProjectSandboxes(t.Context())
	if usage, err := svc.Capacity(); err != nil || usage.Used != 0 || state.fg.Has(failed.Name) {
		t.Fatal("failed guest not reclaimed on retry")
	}
}

func TestProjectTakeoverMissingArchiveCanBeRepaired(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	key := row.RecoveryPoints[0].Key
	ctx := t.Context()
	rc, err := f.store.Open(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rc.Close(); err != nil {
			t.Errorf("close recovery archive: %v", err)
		}
	}()
	if err := sandboxrecords.NewRecords(f.db).ReserveRecovery(row.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.sbx.EnsureRunning(ctx, row.ID); err == nil {
		t.Fatal("reported readiness without an archive")
	}
	if c, err := f.sbx.Capacity(); err != nil || c.Used != 0 || f.recovery(t).RecoveryPoints[0].Key != key {
		t.Fatal("missing archive retained the slot or lost its recovery point")
	}
	if _, err := f.store.Put(ctx, key, rc); err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.Wake(ctx, row.ID); err != nil || len(f.exec.restoredArchives()) != 1 {
		t.Fatalf("restore after repair: %v", err)
	}
}

func TestProjectTakeoverCancelsLostHeartbeat(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	records := sandboxrecords.NewRecords(f.db)
	if err := records.AcquireWorkspace(ctx, row.ID, "old", true, -time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := records.AcquireWorkspace(ctx, row.ID, "peer", true, workspaceLease); err != nil {
		t.Fatal(err)
	}
	release := keepLease(ctx, records, row.ID, "old", cancel, nil, 30*time.Millisecond)
	defer release()
	select {
	case <-ctx.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("operation survived failed heartbeat")
	}
	release()
	if err := records.CheckWorkspace(t.Context(), row.ID, "peer"); err != nil {
		t.Fatal("old release cleared newer writer")
	}
}
