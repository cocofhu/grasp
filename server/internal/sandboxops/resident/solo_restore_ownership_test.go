package resident

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solobackup"
)

func TestSoloCorruptInterruptedResume(t *testing.T) {
	f := newStopFixture(t)
	row := f.stop(t)
	if marked, err := f.solo.MarkSoloStarting(&row, time.Now()); !marked || err != nil {
		t.Fatal(err)
	}
	box := f.recovery(t)
	// The old worker reserved a slot but never finished Start. The archive
	// is now corrupt. Its metadata and deletion state remain unchanged.
	if err := f.db.Model(box).Update("status", models.SandboxStatusResuming).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Put(t.Context(), box.RecoveryPoints[0].Key, strings.NewReader("damaged")); err != nil {
		t.Fatal(err)
	}
	peer := newStopPeer(t, f)
	ctx := t.Context()
	peer.sbx.ReconcileOnStartup(ctx, nil)
	peer.solo.ReconcileSandboxReferences()
	// An unavailable store does not establish that the archive is corrupt.
	peer.sbx.SetBackupStore(nil)
	peer.sbx.RetryRecoveryCleanup(ctx)
	peer.sbx.RecoverSoloSandboxes(ctx)
	if got := peer.row(t); got.Status != models.SoloStatusStarting {
		t.Fatalf("temporary store outage ended the retry: %s, %q", got.Status, got.Error)
	}
	peer.sbx.SetBackupStore(f.store)
	for range 3 {
		peer.sbx.RetryRecoveryCleanup(ctx)
		peer.sbx.RecoverSoloSandboxes(ctx)
		peer.solo.RestoreQueuedTurns()
	}
	current := peer.row(t)
	if current.Status != models.SoloStatusStopped || !strings.Contains(current.Error, "checksum") {
		t.Fatalf("session=%s, error=%q", current.Status, current.Error)
	}
	points := peer.recovery(t).RecoveryPoints
	if len(points) != 1 || points[0].Deleting || points[0].Key != box.RecoveryPoints[0].Key || len(f.exec.restoredArchives()) != 0 {
		t.Fatalf("unexpected recovery points or extraction: %v", points)
	}
	// Repairing the object allows the same session to resume on request.
	if _, err := f.store.Put(ctx, points[0].Key, strings.NewReader("workspace-archive-v1")); err != nil {
		t.Fatal(err)
	}
	resumeStoppedSolo(t, peer)
}

func TestSoloPeriodicLaunchBridge(t *testing.T) {
	f := newStopFixture(t)
	peer := newStopPeer(t, f)
	ctx := t.Context()
	peer.sbx.ReconcileOnStartup(ctx, nil)
	row := models.SoloSession{ID: "pending", UserID: "alice", AgentName: "agentA", Status: models.SoloStatusStarting}
	box := models.Sandbox{
		Name: "provisional", ThreadID: row.ID, RunID: "solo-pending", Profile: row.AgentName,
		Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusCreating,
		RecoveryPhase: models.SandboxRecoveryPhaseLaunching,
	}
	if err := f.db.Create(&box).Error; err != nil {
		t.Fatal(err)
	}
	row.SandboxID = box.ID
	if err := f.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	f.fg.Seed("guest-1")
	f.fg.SetEndpoints("guest-1", map[string]string{"session": "127.0.0.1:1"})
	f.fg.SetLabel("guest-1", sandbox.CorrelationNameKey(), box.Name)
	var checks atomic.Int32
	peer.sbx.soloBridgeReady = func(context.Context, *sandbox.Sandbox) error {
		checks.Add(1)
		return errors.New("ACP unavailable")
	}
	peer.sbx.RecoverSoloSandboxes(ctx)
	peer.solo.RestoreQueuedTurns()
	current, err := peer.solo.Load(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	seen, err := peer.sbx.Get(row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	if checks.Load() == 0 || current.Status != models.SoloStatusStarting || seen.RecoveryPhase != models.SandboxRecoveryPhaseAdopted {
		t.Fatalf("ACP checks=%d, session=%s, sandbox=%s, phase=%q, endpoint=%s:%d", checks.Load(), current.Status, seen.Status, seen.RecoveryPhase, seen.Host, seen.ACPPort)
	}
	peer.sbx.soloBridgeReady = bridgeAlwaysReady
	peer.sbx.RecoverSoloSandboxes(ctx)
	current, err = peer.solo.Load(row.ID)
	if err != nil || current.Status != models.SoloStatusRunning || current.SandboxID != box.ID {
		t.Fatalf("adoption after bridge recovery: %+v, %v", current, err)
	}
}

type delayedRestoreStore struct {
	solobackup.Store
	opens            atomic.Int32
	started, proceed chan struct{}
}

func (s *delayedRestoreStore) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	file, err := s.Store.Open(ctx, key)
	if err == nil && s.opens.Add(1) == 2 {
		close(s.started)
		select {
		case <-s.proceed:
		case <-ctx.Done():
			_ = file.Close()
			return nil, ctx.Err()
		}
	}
	return file, err
}

func TestSoloExpiredRestore(t *testing.T) {
	f := newStopFixture(t)
	row := f.stop(t)
	peer := newStopPeer(t, f)
	slow := &delayedRestoreStore{Store: f.store, started: make(chan struct{}), proceed: make(chan struct{})}
	f.sbx.SetBackupStore(slow)
	release := sync.OnceFunc(func() { close(slow.proceed) })
	defer release()
	ctx := t.Context()
	if _, err := f.solo.Resume(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-slow.started:
	case <-time.After(5 * time.Second):
		t.Fatal("no archive open")
	}
	// Advance the two lease timestamps as if the worker were suspended
	// for more than a TTL while holding its open copy of v1.
	result := f.db.Model(&models.Setting{}).Where("value LIKE ? OR value LIKE ?", "resume.%", "transition.%").
		Update("updated_at", time.Now().Add(-3*time.Minute))
	if result.Error != nil || result.RowsAffected != 2 {
		t.Fatalf("expire: %d, %v", result.RowsAffected, result.Error)
	}
	peer.sbx.RetryRecoveryCleanup(ctx)
	peer.sbx.RecoverSoloSandboxes(ctx)
	peer.solo.RestoreQueuedTurns()
	peer.waitStatus(t, models.SoloStatusRunning)
	changeWorkspaceArchive(peer, "v2")
	peer.stop(t)
	resumeStoppedSolo(t, peer)
	before := peer.recovery(t)
	release()
	unlock, err := f.sbx.LockRecovery(ctx, row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	got := f.exec.restoredArchives()
	if len(got) != 2 || got[0] != "workspace-archive-v1" || got[1] != "v2" {
		t.Fatalf("restore order %q, session=%s, sandbox=%s", got, f.row(t).Status, f.recovery(t).Status)
	}
	if after := f.recovery(t); !after.UpdatedAt.Equal(before.UpdatedAt) || after.Status != models.SandboxStatusRunning {
		t.Fatalf("expired worker changed resident: before=%v after=%v status=%s", before.UpdatedAt, after.UpdatedAt, after.Status)
	}
}
