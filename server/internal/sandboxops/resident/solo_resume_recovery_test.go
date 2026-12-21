package resident

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/soloflow"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func newStopPeer(t *testing.T, f *stopFixture) *stopFixture {
	t.Helper()
	rs := NewSandboxService(f.db, f.sbx.Manager(), f.sbx.skills, nil, SandboxOptions{
		Max: 3, ProfilesRoot: t.TempDir(), MCPEndpoint: "http://mcp.local", ModelBinding: sandboxTestModelResolver, BridgeReady: bridgeAlwaysReady,
	}, ledgertest.Writer(f.db))
	s := solosession.NewSoloService(f.db, rs, f.sbx.skills, project.New(f.db, nil, nil))
	s.SetChatterForTest(newRestoreChat(false))
	s.SetBackupStore(f.store)
	return &stopFixture{solo: s, sbx: rs, fg: f.fg, db: f.db, exec: f.exec, store: f.store, id: f.id}
}

func resumeStoppedSolo(t *testing.T, f *stopFixture) {
	t.Helper()
	if _, err := f.solo.Resume(t.Context(), f.id, "alice"); err != nil {
		t.Fatal(err)
	}
	f.waitStatus(t, models.SoloStatusRunning)
}

func changeWorkspaceArchive(f *stopFixture, version string) {
	f.exec.mu.Lock()
	f.exec.archive = version
	f.exec.mu.Unlock()
}

func TestSoloLatePrunePreservesNewerArchive(t *testing.T) {
	f := newStopFixture(t)
	f.sbx.SetBackupKeep(1)
	f.stop(t)
	v1 := f.recovery(t).RecoveryPoints[0].Key
	resumeStoppedSolo(t, f)
	peer := newStopPeer(t, f)
	peer.sbx.SetBackupKeep(1)
	changeWorkspaceArchive(f, "workspace-archive-v2")
	entered := make(chan struct{})
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	f.sbx.SetBackupStore(recoveryPruneObserver{Store: f.store, delete: func(ctx context.Context, key string) error {
		if key == v1 {
			close(entered)
			select {
			case <-gate:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return f.store.Delete(ctx, key)
	}})
	// The original control plane finishes Stop but is still deleting v1.
	if _, err := f.solo.Stop(t.Context(), f.id, "alice"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("prune did not start")
	}
	v2 := f.recovery(t).RecoveryPoints[0].Key
	resumeStoppedSolo(t, peer)
	changeWorkspaceArchive(f, "workspace-archive-v3")
	peer.stop(t)
	v3 := peer.recovery(t).RecoveryPoints[0].Key
	if v3 == v2 {
		t.Fatal("expected new archive")
	}
	release()
	unlock, err := f.sbx.LockRecovery(t.Context(), f.row(t).SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if points := f.recovery(t).RecoveryPoints; len(points) != 1 || points[0].Key != v3 {
		t.Fatalf("late cleanup replaced the latest archive %s with %+v", v3, points)
	}
	resumeStoppedSolo(t, peer)
	if got := f.exec.restoredArchives(); !slices.Equal(got, []string{"workspace-archive-v1", "workspace-archive-v2", "workspace-archive-v3"}) {
		t.Fatalf("restored archives = %q", got)
	}
}

func TestSoloInterruptedFileResumeReplaysHistory(t *testing.T) {
	f := newStopFixture(t)
	if err := f.db.Create(&models.SoloMessage{ID: "old", SessionID: f.id, Role: "user", Content: "build the login page", Status: "ok"}).Error; err != nil {
		t.Fatal(err)
	}
	row := f.stop(t)
	if ok, err := f.solo.MarkSoloStarting(&row, time.Now()); !ok || err != nil {
		t.Fatalf("start failed: %t %v", ok, err)
	}
	_, warm, err := f.sbx.EnsureRunning(t.Context(), row.SandboxID)
	if err != nil || warm {
		t.Fatalf("expected cold restore: warm=%t, err=%v", warm, err)
	}
	// Simulate exit between recording the restored guest and marking its history for replay.
	peer := newStopPeer(t, f)
	peer.sbx.ReconcileOnStartup(t.Context(), nil)
	peer.solo.ReconcileSandboxReferences()
	peer.sbx.RecoverSoloSandboxes(t.Context())
	peer.solo.RestoreQueuedTurns()
	got := peer.row(t)
	if got.Status != models.SoloStatusRunning || !got.ResumeContextPending || len(f.exec.restoredArchives()) != 1 {
		t.Fatalf("file restores=%d, session=%s, resume_context_pending=%v", len(f.exec.restoredArchives()), got.Status, got.ResumeContextPending)
	}
	chat := newRestoreChat(false)
	peer.solo.SetChatterForTest(chat)
	if _, err := peer.solo.SendWithReferences(f.id, "alice", "now add logout", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first turn after recovery", func() bool {
		current, err := peer.solo.Get(t.Context(), f.id, "alice")
		return err == nil && len(chat.Seen()) == 1 && !current.Busy
	})
	if prompt := chat.Seen()[0]; !strings.Contains(prompt, "build the login page") || peer.row(t).ResumeContextPending {
		t.Fatalf("history not replayed exactly once, first prompt = %q", prompt)
	}
}

func TestSoloStaleWakeAfterPeerStop(t *testing.T) {
	f := newStopFixture(t)
	f.sbx.SetBackupKeep(2)
	f.stop(t)
	resumeStoppedSolo(t, f)
	peer := newStopPeer(t, f)
	peer.sbx.SetBackupKeep(2)
	changeWorkspaceArchive(f, "workspace-archive-v2")
	original := f.sbx.resumeGuest
	f.sbx.resumeGuest = func(ctx context.Context, target sandboxapi.ResumeTarget, prepare func() (sandbox.Spec, error)) (*sandbox.Sandbox, bool, error) {
		// After local read of running, delay the probe until the peer finishes Stop.
		peer.stop(t)
		return original(ctx, target, prepare)
	}
	_, err := f.solo.Wake(t.Context(), f.id, "alice")
	box := f.recovery(t)
	if err == nil || box.Status != models.SandboxStatusStopped || f.row(t).Status != models.SoloStatusStopped || len(f.exec.restoredArchives()) != 1 {
		t.Fatalf("wake err=%v, session=%s, guest=%s, restored=%v", err, f.row(t).Status, box.Status, f.exec.restoredArchives())
	}
}

func TestSoloInterruptedSnapshotGone(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = sandbox.DriverE2B
	row := f.stop(t)
	ctx := t.Context()
	if ok, err := f.solo.MarkSoloStarting(&row, time.Now()); !ok || err != nil {
		t.Fatalf("start failed: %t %v", ok, err)
	}
	box := f.recovery(t)
	if err := f.db.Model(box).Update("status", models.SandboxStatusResuming).Error; err != nil {
		t.Fatal(err)
	}
	f.fg.SetStatus(box.Name, string(models.SandboxObservationNotFound))
	peer := newStopPeer(t, f)
	peer.sbx.ReconcileOnStartup(ctx, nil)
	peer.solo.ReconcileSandboxReferences()
	frames, unsubscribe, err := peer.solo.Subscribe(row.ID, row.UserID, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	<-frames // initial queue state
	for n := 0; n < 3; n++ {
		peer.sbx.RetryRecoveryCleanup(ctx)
		peer.sbx.RecoverSoloSandboxes(ctx)
		peer.sbx.ReleaseVanishedSoloSandboxes(ctx)
		peer.solo.RestoreQueuedTurns()
	}
	current := peer.row(t)
	if current.Status != models.SoloStatusStopped || current.Error == "" || current.SandboxID != box.ID {
		t.Fatalf("lost snapshot left session=%s, sandbox=%d, error=%q", current.Status, current.SandboxID, current.Error)
	}
	var stopped int
	for len(frames) > 0 {
		frame := <-frames
		if frame.Event == "status" && frame.Payload["status"] == string(models.SoloStatusStopped) && frame.Payload["error"] == current.Error {
			stopped++
		}
	}
	if stopped != 1 {
		t.Fatalf("received %d stopped events for one lost snapshot", stopped)
	}
	if _, err := peer.solo.Restart(ctx, f.id, "alice"); err != nil {
		t.Fatalf("cannot restart after confirmed loss: %v", err)
	}
	peer.waitStatus(t, models.SoloStatusRunning)
}

func TestSoloQueuedInterruptedResumeChecksBridge(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = sandbox.DriverE2B
	row := f.stop(t)
	ctx := t.Context()
	if ok, err := f.solo.MarkSoloStarting(&row, time.Now()); !ok || err != nil {
		t.Fatalf("start failed: %t %v", ok, err)
	}
	payload, err := json.Marshal(&soloflow.Turn{ID: "queued", Text: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	if err := chatsession.NewPendingStore(f.db).Save(soloflow.PendingSurface, row.ID, []chatsession.PendingTurn{{ID: "queued", Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	peer := newStopPeer(t, f)
	chat := newRestoreChat(false)
	peer.solo.SetChatterForTest(chat)
	var calls atomic.Int32
	peer.sbx.soloBridgeReady = func(context.Context, *sandbox.Sandbox) error {
		calls.Add(1)
		return errors.New("bridge not ready")
	}
	peer.sbx.ReconcileOnStartup(ctx, nil)
	peer.solo.ReconcileSandboxReferences()
	peer.sbx.RecoverSoloSandboxes(ctx)
	peer.solo.RestoreQueuedTurns()
	got, box := peer.row(t), peer.recovery(t)
	if got.Status != models.SoloStatusStarting || calls.Load() == 0 || box.RecoveryPhase != models.SandboxRecoveryPhaseUnset ||
		box.Status != models.SandboxStatusRunning || len(chat.Seen()) != 0 {
		t.Fatalf("ACP checks=%d, session=%s, guest=%s, phase=%q, turns=%q", calls.Load(), got.Status, box.Status, box.RecoveryPhase, chat.Seen())
	}
	// Another restart would settle a started turn as interrupted even if
	// the bridge never received it. Keep the durable turn unclaimed.
	pending := chatsession.NewPendingStore(f.db)
	items, _, err := pending.Load(soloflow.PendingSurface)
	if err != nil || len(items[row.ID]) != 1 || items[row.ID][0].Started {
		t.Fatalf("pending turns before second startup: %v, %v", items, err)
	}
	peer = newStopPeer(t, f)
	peer.solo.SetChatterForTest(chat)
	peer.sbx.ReconcileOnStartup(ctx, nil)
	peer.solo.ReconcileSandboxReferences()
	for range 2 {
		peer.sbx.RecoverSoloSandboxes(ctx)
		peer.solo.RestoreQueuedTurns()
	}
	waitFor(t, "queued turn after bridge recovery", func() bool {
		current, err := peer.solo.Get(ctx, f.id, "alice")
		return err == nil && len(chat.Seen()) != 0 && !current.Busy
	})
	if got := peer.row(t); got.Status != models.SoloStatusRunning || got.ResumeContextPending || len(chat.Seen()) != 1 {
		t.Fatalf("snapshot resume session=%s, context pending=%v, turns=%q", got.Status, got.ResumeContextPending, chat.Seen())
	}
	if items, _, err := pending.Load(soloflow.PendingSurface); err != nil || len(items[row.ID]) != 0 {
		t.Fatalf("pending turns after delivery: %v, %v", items, err)
	}
}

func TestSoloManualResumeWaitsForBridge(t *testing.T) {
	f := newStopFixture(t)
	row := f.stop(t)
	f.sbx.soloBridgeReady = func(context.Context, *sandbox.Sandbox) error {
		return errors.New("bridge not ready")
	}
	if _, err := f.solo.Resume(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "restored guest awaiting the bridge", func() bool {
		box := f.recovery(t)
		return box.Status == models.SandboxStatusRunning && box.Error != ""
	})
	peer := newStopPeer(t, f)
	waitFor(t, "peer reconnect", func() bool {
		peer.sbx.RecoverSoloSandboxes(t.Context())
		return peer.row(t).Status == models.SoloStatusRunning
	})
	if restored := f.exec.restoredArchives(); len(restored) != 1 {
		t.Fatalf("bridge retry extracted the workspace again: %q", restored)
	}
}
