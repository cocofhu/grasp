package session

import (
	"sync"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

// Hold one write before opening a transaction so a peer can commit a
// complete lifecycle transition while the original observation is stale.
func holdSoloStatusWrite(t *testing.T, db *gorm.DB, status any) (func() bool, func()) {
	t.Helper()
	var held atomic.Bool
	ctx := t.Context()
	release := make(chan struct{})
	if err := db.Callback().Update().Before("gorm:begin_transaction").Register("hold-resident-write", func(q *gorm.DB) {
		updates, ok := q.Statement.Dest.(map[string]any)
		if !ok || updates["status"] != status || !held.CompareAndSwap(false, true) {
			return
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
	}); err != nil {
		t.Fatal(err)
	}
	return held.Load, sync.OnceFunc(func() { close(release) })
}

func requireRunningSoloGuest(t *testing.T, s *SoloService, rs *SandboxService, gw *sandboxtest.FakeGateway, row models.SoloSession) {
	t.Helper()
	current, err := s.Load(row.ID)
	if err != nil || current.Status != models.SoloStatusRunning || current.SandboxID != row.SandboxID {
		t.Fatalf("session did not retain the running guest: %+v, %v", current, err)
	}
	guest, err := rs.Get(row.SandboxID)
	if err != nil || guest.Status != models.SandboxStatusRunning || guest.CleanupPending {
		t.Fatalf("resident is not running: %+v, %v", guest, err)
	}
	if status, err := gw.Client().LiveStatus(t.Context(), guest.Name); err != nil || status != string(models.SandboxObservationRunning) {
		t.Fatalf("gateway status = %q, %v", status, err)
	}
}

func TestSoloStopWorkerAfterPeerResume(t *testing.T) {
	for _, stage := range []string{"before reclaim", "before save"} {
		t.Run(stage, func(t *testing.T) {
			s, rs, gw, db, row, box := runningSoloSnapshot(t)
			live, peer := soloRecoveryPeer(s, rs, db)
			ctx := t.Context()
			var held func() bool
			var unblock func()
			if stage == "before reclaim" {
				unlock, err := rs.LockRecovery(ctx, box.ID)
				if err != nil {
					t.Fatal(err)
				}
				unblock = sync.OnceFunc(unlock)
			} else {
				held, unblock = holdSoloStatusWrite(t, db, models.SandboxStatusSaving)
			}
			defer unblock()
			if _, err := s.Stop(ctx, row.ID, row.UserID); err != nil {
				t.Fatal(err)
			}
			if held != nil {
				waitFor(t, "worker awaiting save", held)
			}
			peer.RetryRecoveryCleanup(ctx)
			if _, err := live.Resume(ctx, row.ID, row.UserID); err != nil {
				t.Fatal(err)
			}
			waitForSoloNotices(t, live, row, 1)
			requireRunningSoloGuest(t, live, peer, gw, row)
			unblock()
			waitForSoloNotices(t, live, row, 2)
			peer.RetryRecoveryCleanup(ctx)
			requireRunningSoloGuest(t, live, peer, gw, row)
		})
	}
}

func TestSoloPeerRepairsLostResumeWrite(t *testing.T) {
	s, rs, gw, db, row, _ := stoppedSolo(t)
	ctx := t.Context()
	if err := db.Exec("CREATE TRIGGER offline BEFORE UPDATE OF status ON solo_sessions WHEN NEW.status = 'running' BEGIN SELECT RAISE(ABORT,'offline'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resume(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitForSoloNotices(t, s, row, 1)
	if current, err := s.Load(row.ID); err != nil || current.Status != models.SoloStatusStarting {
		t.Fatalf("resume write unexpectedly succeeded: %+v, %v", current, err)
	}
	if err := db.Exec("DROP TRIGGER offline").Error; err != nil {
		t.Fatal(err)
	}
	live, peer := soloRecoveryPeer(s, rs, db)
	peer.ReconcileOnStartup(ctx, nil)
	live.ReconcileSandboxReferences()
	live.RestoreQueuedTurns()
	requireRunningSoloGuest(t, live, peer, gw, row)
}

func TestSoloLegacyAdoptionRetriesListOutage(t *testing.T) {
	for _, status := range []models.SandboxStatus{models.SandboxStatusCreating, models.SandboxStatusPulling, models.SandboxStatusError} {
		t.Run(string(status), func(t *testing.T) {
			s, rs, gw, db, row, box := interruptedSoloLaunch(t, models.SandboxRecoveryPhaseUnset, models.SoloStatusStarting, false)
			ctx := t.Context()
			if err := db.Model(&box).Updates(map[string]any{"status": status, "recovery_phase": nil}).Error; err != nil {
				t.Fatal(err)
			}
			gw.FailList = true
			rs.ReconcileOnStartup(ctx, nil)
			rs.RecoverSoloSandboxes(ctx)
			if guest, err := rs.Get(box.ID); err != nil || guest.Name != box.Name || guest.CleanupPending || !gw.Has("guest-123") {
				t.Fatalf("lost legacy reservation during gateway outage: %+v, %v", guest, err)
			}
			gw.FailList = false
			rs.RecoverSoloSandboxes(ctx)
			rs.RecoverSoloSandboxes(ctx)
			s.RestoreQueuedTurns()
			requireRunningSoloGuest(t, s, rs, gw, row)
		})
	}
}

func TestSoloDelayedSweepConfirmationAfterSecondStop(t *testing.T) {
	s, rs, _, db, row, _ := stoppedSolo(t)
	live, peer := soloRecoveryPeer(s, rs, db)
	ctx := t.Context()
	if err := db.Model(&row).Update("status", models.SoloStatusStopping).Error; err != nil {
		t.Fatal(err)
	}
	held, unblock := holdSoloStatusWrite(t, db, models.SoloStatusStopped)
	done := make(chan struct{})
	go func() { defer close(done); rs.RetryRecoveryCleanup(ctx) }()
	defer func() { unblock(); <-done }()
	waitFor(t, "first sweep confirming stop", held)
	peer.RetryRecoveryCleanup(ctx)
	if _, err := live.Resume(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitForSoloNotices(t, live, row, 1)
	next, err := live.Load(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := live.MarkSoloStopping(next); err != nil || !ok {
		t.Fatalf("second stop: %t, %v", ok, err)
	}
	unblock()
	<-done
	if current, err := live.Load(row.ID); err != nil || current.Status != models.SoloStatusStopping {
		t.Fatalf("old sweep completed a new stop: %+v, %v", current, err)
	}
}

func TestSoloStaleAdoptionAfterStop(t *testing.T) {
	s, rs, gw, db, row, box := interruptedSoloLaunch(t, models.SandboxRecoveryPhaseUnset, models.SoloStatusStarting, false)
	gw.Driver = sandboxgw.DriverE2B
	stubIdleSoloGuest(t)
	live, peer := soloRecoveryPeer(s, rs, db)
	ctx := t.Context()
	held, unblock := holdSoloStatusWrite(t, db, models.SandboxStatusRunning)
	done := make(chan struct{})
	go func() { defer close(done); rs.ReconcileOnStartup(ctx, nil) }()
	defer func() { unblock(); <-done }()
	waitFor(t, "first instance observed running", held)
	peer.RecoverSoloSandboxes(ctx)
	requireRunningSoloGuest(t, live, peer, gw, row)
	if _, err := live.Stop(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitForSoloNotices(t, live, row, 1)
	unblock()
	<-done
	if current, err := live.Load(row.ID); err != nil || current.Status != models.SoloStatusStopped {
		t.Fatalf("stale observation reopened session: %+v, %v", current, err)
	}
	if guest, err := peer.Get(box.ID); err != nil || guest.Status != models.SandboxStatusStopped || guest.Name != "guest-123" {
		t.Fatalf("stale observation reopened guest: %+v, %v", guest, err)
	}
	if capacity, err := peer.Capacity(); err != nil || capacity.Used != 0 {
		t.Fatalf("stale observation reclaimed capacity: %+v, %v", capacity, err)
	}
}

func TestSoloConcurrentWakeAfterProviderPause(t *testing.T) {
	s, rs, gw, db, row, box := runningSoloSnapshot(t)
	ctx := t.Context()
	_, peer := soloRecoveryPeer(s, rs, db)
	// The provider paused the guest while the database still says running.
	gw.SetStatus(box.Name, string(models.SandboxObservationStopped))
	var starts atomic.Int32
	gw.OnStart = func(_ sandboxgw.GWStartOptions) {
		if starts.Add(1) == 1 {
			_, _, _ = peer.EnsureRunning(ctx, box.ID)
		}
	}
	if _, err := s.Wake(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	if n := starts.Load(); n != 1 {
		t.Fatalf("gateway received %d starts for the same guest", n)
	}
}
