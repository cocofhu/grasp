package session

import (
	"context"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func interruptedSoloLaunch(t *testing.T, phase models.SandboxRecoveryPhase, status models.SoloStatus, cleanup bool) (*SoloService, *SandboxService, *sandboxtest.FakeGateway, *gorm.DB, models.SoloSession, models.Sandbox) {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	s, rs, gw, db := newSoloFixture(t, port, 2)
	box := models.Sandbox{
		Name: sandboxgw.NewContainerName(), Profile: "agentA", ThreadID: "rescue", RunID: "solo-rescue",
		Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusCreating, RecoveryPhase: phase, CleanupPending: cleanup,
	}
	if err := db.Create(&box).Error; err != nil {
		t.Fatal(err)
	}
	row := models.SoloSession{ID: box.ThreadID, AgentName: box.Profile, UserID: "alice", SandboxID: box.ID, Status: status}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	gw.Seed("guest-123")
	gw.SetLabel("guest-123", sandboxgw.CorrelationNameKey(), box.Name)
	return s, rs, gw, db, row, box
}

// The old version persisted a reservation with no launch phase. A close
// commits after the gateway accepted Create but before the real ID is saved.
func TestSoloLegacyCloseAfterCreate(t *testing.T) {
	for _, pending := range []bool{false, true} {
		label := "before intent"
		if pending {
			label = "after intent"
		}
		t.Run(label, func(t *testing.T) {
			s, rs, gw, _, _, box := interruptedSoloLaunch(t, models.SandboxRecoveryPhaseUnset, models.SoloStatusClosed, pending)
			rs.ReconcileOnStartup(t.Context(), nil)
			s.ReconcileSandboxReferences()
			rs.RecoverSoloSandboxes(t.Context())
			s.RestoreQueuedTurns()
			rs.RetryRecoveryCleanup(t.Context())
			_, err := rs.Get(box.ID)
			if gw.Has("guest-123") || err == nil {
				t.Fatalf("after upgrade and retry: local row=%t, gateway guest=%t", err == nil, gw.Has("guest-123"))
			}
		})
	}
}

// Save the recovered gateway ID but lose the state writes. Neither control
// plane restarts again after the database becomes writable.
func TestSoloAdoptionRetriesStatusWrite(t *testing.T) {
	s, rs, gw, db, row, box := interruptedSoloLaunch(t, models.SandboxRecoveryPhaseLaunching, models.SoloStatusStarting, false)
	if err := db.Exec("CREATE TRIGGER offline BEFORE UPDATE OF status ON sandboxes BEGIN SELECT RAISE(ABORT, 'offline'); END").Error; err != nil {
		t.Fatal(err)
	}
	rs.ReconcileOnStartup(t.Context(), nil)
	s.ReconcileSandboxReferences()
	curr, err := rs.Get(box.ID)
	if err != nil || curr.Name != "guest-123" || curr.RecoveryPhase != models.SandboxRecoveryPhaseAdopted || !gw.Has(curr.Name) {
		t.Fatal("did not adopt guest", err)
	}
	if err := db.Exec("DROP TRIGGER offline").Error; err != nil {
		t.Fatal(err)
	}
	rs.RecoverSoloSandboxes(t.Context())
	s.RestoreQueuedTurns()
	rs.RetryRecoveryCleanup(t.Context())
	guest, err := rs.Get(box.ID)
	if err != nil {
		t.Fatal(err)
	}
	current, err := s.Load(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if guest.Name != "guest-123" || !gw.Has(guest.Name) || guest.Status != models.SandboxStatusRunning ||
		guest.RecoveryPhase != models.SandboxRecoveryPhaseUnset || current.Status != models.SoloStatusRunning {
		t.Fatalf("after retry: gateway guest=%t, resident=%s, phase=%q, session=%s", gw.Has(guest.Name), guest.Status, guest.RecoveryPhase, current.Status)
	}
}

func stubIdleSoloGuest(t *testing.T) {
	t.Helper()
	t.Cleanup(sandboxgw.SetExecHook(func(_ context.Context, _ string, _ int, command string, _ io.Reader) ([]byte, error) {
		if strings.Contains(command, "'python3' '-'") {
			return []byte(`{"busy":false}`), nil
		}
		return nil, nil
	}))
}

func runningSoloSnapshot(t *testing.T) (*SoloService, *SandboxService, *sandboxtest.FakeGateway, *gorm.DB, models.SoloSession, models.Sandbox) {
	t.Helper()
	s, rs, gw, db, row, box := stoppedSolo(t)
	stubIdleSoloGuest(t)
	previous := time.Now().Add(-time.Minute).Truncate(time.Millisecond)
	if err := db.Model(&row).Updates(map[string]any{"status": models.SoloStatusRunning, "last_active_at": &previous}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&box).Update("status", models.SandboxStatusRunning).Error; err != nil {
		t.Fatal(err)
	}
	gw.Seed(box.Name)
	return s, rs, gw, db, row, box
}

func waitForSoloNotices(t *testing.T, s *SoloService, row models.SoloSession, n int) {
	t.Helper()
	waitFor(t, "lifecycle notices", func() bool {
		messages, err := s.Messages(row.ID, row.UserID)
		return err == nil && len(messages) == n
	})
}

func soloRecoveryPeer(s *SoloService, rs *SandboxService, db *gorm.DB) (*SoloService, *SandboxService) {
	peer := NewSandboxService(db, rs.Manager(), s.agents.(*agentcatalog.Service), nil, SandboxOptions{
		Max: 3, ModelBinding: sandboxTestModelResolver,
		BridgeReady: func(context.Context, *sandboxgw.Sandbox) error { return nil },
	}, ledgertest.Writer(db))
	return NewSoloService(db, peer, s.agents, s.projects), peer
}

func TestSoloStopConfirmationAfterPeerResume(t *testing.T) {
	s, rs, gw, db, row, box := runningSoloSnapshot(t)
	ctx := t.Context()
	live, peer := soloRecoveryPeer(s, rs, db)
	// The gateway and resident have saved the snapshot. Hold the explicit
	// stop's notification before its database write.
	resume := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(resume) })
	defer unblock()
	var held atomic.Bool
	if err := db.Callback().Update().Before("gorm:begin_transaction").Register("pause-confirm-stop", func(q *gorm.DB) {
		updates, ok := q.Statement.Dest.(map[string]any)
		if !ok || updates["status"] != models.SoloStatusStopped || !held.CompareAndSwap(false, true) {
			return
		}
		select {
		case <-resume:
		case <-ctx.Done():
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stop(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "saved guest before stop notification", held.Load)
	peer.RetryRecoveryCleanup(ctx)
	if curr, err := live.Load(row.ID); err != nil || curr.Status != models.SoloStatusStopped {
		t.Fatalf("peer didn't see stop: %v %v", curr, err)
	}
	if _, err := live.Resume(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitForSoloNotices(t, live, row, 1)
	if curr, err := live.Load(row.ID); err != nil || curr.Status != models.SoloStatusRunning {
		t.Fatalf("peer didn't resume: %v %v", curr, err)
	}
	unblock()
	waitForSoloNotices(t, live, row, 2)
	peer.RetryRecoveryCleanup(ctx)
	curr, err := live.Load(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	guest, err := peer.Get(box.ID)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := gw.Client().LiveStatus(ctx, box.Name)
	if err != nil {
		t.Fatal(err)
	}
	if curr.Status != models.SoloStatusRunning || guest.Status != models.SandboxStatusRunning || actual != string(models.SandboxObservationRunning) {
		t.Fatalf("after late stop confirmation: session=%s, resident=%s, gateway=%s", curr.Status, guest.Status, actual)
	}
}

// Hold Close after reading a running session. A complete Stop and Resume
// now reuse its sandbox and restart count with a newer activity timestamp.
func TestSoloCloseAfterStopAndResume(t *testing.T) {
	s, _, gw, db, row, box := runningSoloSnapshot(t)
	ctx := t.Context()
	var paused atomic.Bool
	if err := db.Callback().Query().After("gorm:query").Register("pause-close-after-read", func(q *gorm.DB) {
		snapshot, ok := q.Statement.Dest.(*models.SoloSession)
		if !ok || snapshot.ID != row.ID || !paused.CompareAndSwap(false, true) {
			return
		}
		if _, err := s.Stop(ctx, row.ID, row.UserID); err != nil {
			t.Fatal(err)
		}
		waitForSoloNotices(t, s, row, 1)
		if _, err := s.Resume(ctx, row.ID, row.UserID); err != nil {
			t.Fatal(err)
		}
		waitForSoloNotices(t, s, row, 2)
		fresh, err := s.Load(row.ID)
		if err != nil || fresh.Status != models.SoloStatusRunning || fresh.LastActiveAt == nil || row.LastActiveAt == nil ||
			!fresh.LastActiveAt.After(*row.LastActiveAt) || !gw.Has(box.Name) {
			t.Fatal("failed to complete stop and resume", err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, closeErr := s.Close(ctx, row.ID, row.UserID)
	curr, err := s.Load(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	requireLifecycleConflict(t, closeErr)
	if !paused.Load() || curr.Status != models.SoloStatusRunning || !gw.Has(box.Name) {
		t.Fatalf("stale Close returned %v, status=%s, gateway guest=%t", closeErr, curr.Status, gw.Has(box.Name))
	}
}
