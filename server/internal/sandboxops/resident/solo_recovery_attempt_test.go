package resident

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func attemptExpire(t *testing.T, f *stopFixture, key string) {
	t.Helper()
	q := f.db.Model(&models.Setting{}).Where("value LIKE ?", key+".%").Update("updated_at", time.Now().Add(-3*time.Minute))
	if q.Error != nil || q.RowsAffected != 1 {
		t.Fatalf("expected one %s activity, got %d, %v", key, q.RowsAffected, q.Error)
	}
}

func attemptWaitResume(t *testing.T, f *stopFixture) {
	t.Helper()
	waitFor(t, "resume worker finished", func() bool {
		var n int64
		return f.db.Model(&models.Setting{}).Where("value LIKE ?", "resume.%").Count(&n).Error == nil && n == 0
	})
}

func attemptWaitSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("missing worker signal")
	}
}

// A release recheck is blocked reading the archive. Its replacement completes
// that release and the user resumes the same guest before the read returns.
func TestSoloAttemptDelayedRelease(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	box := f.recovery(t)
	f.fg.FailStop = true
	if _, err := f.solo.Stop(ctx, f.id, "alice"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "pending release", func() bool { return f.row(t).Error != "" })
	if b := f.recovery(t); b.RecoveryPhase != models.SandboxRecoveryPhaseReleasing {
		t.Fatal("no release to retry")
	}
	f.fg.FailStop = false
	peer := newStopPeer(t, f)
	var calls atomic.Int32
	f.fg.OnStop = func() { calls.Add(1) }
	slow := &delayedRestoreStore{Store: f.store, started: make(chan struct{}), proceed: make(chan struct{})}
	slow.opens.Store(1) // delay the first Open on the release retry
	f.sbx.SetBackupStore(slow)
	release := sync.OnceFunc(func() { close(slow.proceed) })
	defer release()
	done := make(chan struct{})
	go func() { defer close(done); f.sbx.RetryRecoveryCleanup(ctx) }()
	attemptWaitSignal(t, slow.started)
	attemptExpire(t, f, "transition")
	peer.sbx.RetryRecoveryCleanup(ctx)
	peer.waitStatus(t, models.SoloStatusStopped)
	resumeStoppedSolo(t, peer)
	attemptWaitResume(t, peer)
	if state, err := peer.sbx.Manager().ProbeStatus(ctx, box.Name); err != nil || state != "running" || calls.Load() != 1 {
		t.Fatalf("before: %s, %v, stops=%d", state, err, calls.Load())
	}
	changeWorkspaceArchive(peer, "user edits after resume")
	release()
	attemptWaitSignal(t, done)
	state, err := peer.sbx.Manager().ProbeStatus(ctx, box.Name)
	if err != nil || state != "running" || calls.Load() != 1 {
		t.Fatalf("stale release: gateway=%q, err=%v, session=%s, resident=%s, stop calls=%d", state, err, f.row(t).Status, f.recovery(t).Status, calls.Load())
	}
}

// Observe the return of the real ResumeSolo. Neither the lease nor the
// state transitions are mocked.
type attemptRecovery struct {
	soloRecovery
	entered, finished chan struct{}
}

func (a *attemptRecovery) ResumeSolo(ctx context.Context, id uint) (bool, error) {
	close(a.entered)
	defer close(a.finished)
	return a.soloRecovery.ResumeSolo(ctx, id)
}

func attemptObserve(f *stopFixture) *attemptRecovery {
	o := &attemptRecovery{f.sbx.soloResident.recovery, make(chan struct{}), make(chan struct{})}
	f.sbx.soloResident.recovery = o
	return o
}

// The original resume has not yet acquired the local resident lock.
func TestSoloAttemptDelayedManualResume(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	row := f.stop(t)
	peer := newStopPeer(t, f)
	observer := attemptObserve(f)
	unlock, err := f.sbx.LockRecovery(ctx, row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(unlock)
	defer release()
	if _, err := f.solo.Resume(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	attemptWaitSignal(t, observer.entered)
	attemptExpire(t, f, "resume")
	peer.sbx.RecoverSoloSandboxes(ctx)
	peer.waitStatus(t, models.SoloStatusRunning)
	changeWorkspaceArchive(peer, "new archive")
	peer.stop(t)
	if b := peer.recovery(t); b.Status != models.SandboxStatusStopped {
		t.Fatal("stop did not complete")
	}
	release()
	attemptWaitSignal(t, observer.finished)
	b := peer.recovery(t)
	state, err := peer.sbx.Manager().ProbeStatus(ctx, b.Name)
	cap, _ := peer.sbx.Capacity()
	if err != nil || b.Status != models.SandboxStatusStopped || len(f.exec.restoredArchives()) != 1 || cap.Used != 0 {
		t.Fatalf("late manual resume: session=%s, resident=%s, gateway=%q, capacity=%d, extracted=%q, err=%v", peer.row(t).Status, b.Status, state, cap.Used, f.exec.restoredArchives(), err)
	}
}

// Reconnect for the first attempt returns after the second attempt's bridge failed.
func TestSoloAttemptDelayedBridge(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	row := f.stop(t)
	peer := newStopPeer(t, f)
	observer := attemptObserve(f)
	started, proceed := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	defer release()
	f.sbx.soloBridgeReady = func(context.Context, *sandbox.Sandbox) error { close(started); <-proceed; return nil }
	if _, err := f.solo.Resume(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	attemptWaitSignal(t, started)
	attemptExpire(t, f, "resume")
	peer.sbx.RecoverSoloSandboxes(ctx)
	peer.waitStatus(t, models.SoloStatusRunning)
	changeWorkspaceArchive(peer, "new archive")
	peer.stop(t)
	peer.sbx.soloBridgeReady = func(context.Context, *sandbox.Sandbox) error { return errors.New("new guest ACP down") }
	if _, err := peer.solo.Resume(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second bridge pending", func() bool { b := peer.recovery(t); return b.Status == models.SandboxStatusRunning && b.Error != "" })
	attemptWaitResume(t, peer)
	if peer.row(t).Status != models.SoloStatusStarting {
		t.Fatal("second attempt not pending")
	}
	release()
	attemptWaitSignal(t, observer.finished)
	b := peer.recovery(t)
	if peer.row(t).Status != models.SoloStatusStarting || b.RecoveryPhase == models.SandboxRecoveryPhaseResumed {
		t.Fatalf("old ACP check accepted for new guest: session=%s, phase=%s, error=%q, extracted=%q", peer.row(t).Status, b.RecoveryPhase, b.Error, f.exec.restoredArchives())
	}
}

func TestSoloAttemptLostSnapshotCapacity(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	f.fg.Driver = sandbox.DriverE2B
	row := f.stop(t)
	if ok, err := f.solo.MarkSoloStarting(&row, time.Now()); !ok || err != nil {
		t.Fatal("failed to start", err)
	}
	box := f.recovery(t)
	if err := f.db.Model(box).Update("status", models.SandboxStatusResuming).Error; err != nil {
		t.Fatal(err)
	}
	f.fg.SetStatus(box.Name, string(models.SandboxObservationNotFound))
	peer := newStopPeer(t, f)
	peer.sbx.ReconcileOnStartup(ctx, nil)
	peer.solo.ReconcileSandboxReferences()
	for range 3 {
		peer.sbx.RetryRecoveryCleanup(ctx)
		peer.sbx.RecoverSoloSandboxes(ctx)
		peer.sbx.ReleaseVanishedSoloSandboxes(ctx)
		peer.solo.RestoreQueuedTurns()
	}
	current := peer.row(t)
	cap, err := peer.sbx.Capacity()
	if current.Status != models.SoloStatusStopped || current.Error == "" || cap.Used != 0 || err != nil {
		t.Fatalf("confirmed missing snapshot: session=%s, sandbox=%s, used=%d, err=%v", current.Status, peer.recovery(t).Status, cap.Used, err)
	}
}

// A missing object requires user action. Keep the recovery point for repair.
func TestSoloAttemptMissingArchive(t *testing.T) {
	f := newStopFixture(t)
	row := f.stop(t)
	ctx := t.Context()
	if ok, err := f.solo.MarkSoloStarting(&row, time.Now()); !ok || err != nil {
		t.Fatal("failed to start", err)
	}
	box := f.recovery(t)
	if err := f.store.Delete(ctx, box.RecoveryPoints[0].Key); err != nil {
		t.Fatal(err)
	}
	peer := newStopPeer(t, f)
	peer.sbx.ReconcileOnStartup(ctx, nil)
	peer.solo.ReconcileSandboxReferences()
	for range 3 {
		peer.sbx.RetryRecoveryCleanup(ctx)
		peer.sbx.RecoverSoloSandboxes(ctx)
		peer.solo.RestoreQueuedTurns()
	}
	got := peer.row(t)
	if got.Status != models.SoloStatusStopped || got.Error == "" || got.SandboxID != row.SandboxID {
		t.Fatalf("local archive missing: session=%s, error=%q, sandbox=%d", got.Status, got.Error, got.SandboxID)
	}
	if _, err := f.store.Put(ctx, box.RecoveryPoints[0].Key, strings.NewReader("workspace-archive-v1")); err != nil {
		t.Fatal(err)
	}
	resumeStoppedSolo(t, peer)
	attemptWaitResume(t, peer)
	if len(peer.exec.restoredArchives()) != 1 {
		t.Fatal("failed to resume from the repaired archive")
	}
}

// Delay the original worker after gateway creation but before CompleteStart.
func TestSoloAttemptLateLaunch(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	peer := newStopPeer(t, f)
	created, proceed := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	defer release()
	f.sbx.launcher = cancelAfterCreate{f.sbx.launcher, func() { close(created); <-proceed }}
	v, err := f.solo.Create(ctx, "alice", solosession.SoloCreateInput{AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	peer.id = v.ID
	attemptWaitSignal(t, created)
	b := peer.recovery(t)
	attemptExpire(t, f, "launch")
	peer.sbx.RecoverSoloSandboxes(ctx)
	peer.solo.RestoreQueuedTurns()
	if got := peer.row(t); got.Status != models.SoloStatusRunning {
		t.Fatalf("not adopted: status=%s, phase=%s", got.Status, peer.recovery(t).RecoveryPhase)
	}
	peer.stop(t)
	before := peer.recovery(t)
	if before.Status != models.SandboxStatusStopped {
		t.Fatal("not stopped")
	}
	release()
	waitFor(t, "original launch worker exited", func() bool { _, busy := f.sbx.launching.Load(b.ID); return !busy })
	after := peer.recovery(t)
	state, err := peer.sbx.Manager().ProbeStatus(ctx, after.Name)
	if err != nil || after.Status != models.SandboxStatusStopped || state != string(models.SandboxObservationExited) {
		t.Fatalf("late CompleteStart: session=%s, resident=%s, gateway=%s, err=%v", peer.row(t).Status, after.Status, state, err)
	}
}

// The old worker passed its final check but its SQL write was delayed
// through a full stop and a second reservation under the same sandbox ID.
func TestSoloAttemptStaleResultWrite(t *testing.T) {
	f := newStopFixture(t)
	row := f.stop(t)
	before, err := f.sbx.Get(row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	stale := f.sbx.resumeTarget(row.SandboxID, before)
	resumeStoppedSolo(t, f)
	attemptWaitResume(t, f)
	f.stop(t)
	if err := f.db.Model(&models.Sandbox{}).Where("id = ?", row.SandboxID).
		Update("status", models.SandboxStatusResuming).Error; err != nil {
		t.Fatal(err)
	}
	if err := stale.RecordRunning(sandboxapi.ResidentEndpoint{Host: "obsolete"}); err == nil {
		t.Fatal("late success overwrote the new reservation")
	}
	stale.RecordFailure(errors.New("obsolete"), false)
	if box := f.recovery(t); box.Status != models.SandboxStatusResuming || box.Error != "" || box.Host == "obsolete" {
		t.Fatalf("late result updated resident: %s, %s, %q", box.Status, box.Host, box.Error)
	}
}
