package session

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

func TestSoloRecoveryResumeInterruptedWithQueuedTurn(t *testing.T) {
	s, rs, gw, db, row, _ := stoppedSolo(t)
	ctx := t.Context()
	if ok, err := s.MarkSoloStarting(&row, time.Now()); !ok || err != nil {
		t.Fatalf("mark starting: %t, %v", ok, err)
	}
	payload, err := json.Marshal(&soloTurn{ID: "queued", Text: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.runtime.PendingStore().Save(soloPendingSurface, row.ID, []chatsession.PendingTurn{{ID: "queued", Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	// Restart before the resume worker enters EnsureRunning.
	live := NewSoloService(db, s.sbx, s.agents, s.projects)
	chat := newRestoreChat(false)
	live.SetChatterForTest(chat)
	live.SetModelAlignerForTest(&recordAligner{})
	rs.ReconcileOnStartup(ctx, nil)
	live.ReconcileSandboxReferences()
	for i := 0; i < 3; i++ {
		rs.RecoverSoloSandboxes(ctx)
		live.RestoreQueuedTurns()
		rs.RetryRecoveryCleanup(ctx)
	}
	requireRunningSoloGuest(t, live, rs, gw, row)
	waitFor(t, "queued turn after recovery", func() bool {
		n, _ := pendingTurnCount(t, live, row.ID)
		return n == 0
	})
	if got := chat.seen(); len(got) != 1 {
		t.Fatalf("restored turns = %q, want one", got)
	}
}

func TestSoloRecoveryRollingUpgradePulling(t *testing.T) {
	ctx := t.Context()
	var ready atomic.Bool
	// While the gateway is pulling the image, the driver cannot find a container yet.
	s, rs, gw, db, _ := newSoloFixtureWithManager(t, 0, 2, func(fg *sandboxtest.FakeGateway) *sandboxgw.Manager {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/sandboxes/slow-guest/status" && !ready.Load() && fg.Has("slow-guest") {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]string{"status": string(models.SandboxObservationNotFound)})
				return
			}
			fg.Server.Config.Handler.ServeHTTP(w, r)
		}))
		t.Cleanup(srv.Close)
		return sandboxgw.NewManager(sandboxgw.NewGatewayClient(srv.URL, ""), sandboxgw.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	})
	// An older instance starts a resident after the newer instance's startup scan.
	rs.ReconcileOnStartup(ctx, nil)
	box := models.Sandbox{Name: sandboxgw.NewContainerName(), Profile: "agentA", ThreadID: "rolling", RunID: "solo-rolling", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusPulling}
	if err := db.Create(&box).Error; err != nil {
		t.Fatal(err)
	}
	row := models.SoloSession{ID: box.ThreadID, UserID: "alice", AgentName: box.Profile, SandboxID: box.ID, Status: models.SoloStatusStarting}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	gw.SetStatus("slow-guest", string(models.SandboxGatewayPulling))
	gw.SetLabel("slow-guest", sandboxgw.CorrelationNameKey(), box.Name)
	rs.RecoverSoloSandboxes(ctx)
	current, err := s.Load(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !gw.Has("slow-guest") || current.Status != models.SoloStatusStarting {
		t.Fatalf("guest retained=%v, session=%s", gw.Has("slow-guest"), current.Status)
	}
	guest, err := rs.Get(box.ID)
	if err != nil || guest.Name != box.Name {
		t.Fatalf("adopted an unfinished launch: %+v, %v", guest, err)
	}
	// Some legacy versions had already persisted the ID while creating.
	if err := db.Model(&box).Update("name", "slow-guest").Error; err != nil {
		t.Fatal(err)
	}
	gw.SetStatus("slow-guest", string(models.SandboxGatewayCreating))
	rs.RecoverSoloSandboxes(ctx)
	if !gw.Has("slow-guest") {
		t.Fatal("deleted a guest still being created under its saved ID")
	}
	gw.Seed("slow-guest")
	ready.Store(true)
	rs.RecoverSoloSandboxes(ctx)
	requireRunningSoloGuest(t, s, rs, gw, row)
}

func TestSoloRecoveryPeriodicMismatchedClose(t *testing.T) {
	_, rs, gw, db, row, box := interruptedSoloLaunch(t, models.SandboxRecoveryPhaseUnset, models.SoloStatusClosed, false)
	ctx := t.Context()
	if err := db.Model(&row).Update("sandbox_id", box.ID+1).Error; err != nil {
		t.Fatal(err)
	}
	rs.RetryRecoveryCleanup(ctx)
	if !gw.Has("guest-123") {
		t.Fatal("cleanup sweep cancelled mismatched guest")
	}
	rs.RecoverSoloSandboxes(ctx)
	if !gw.Has("guest-123") {
		t.Fatal("periodic launch recovery cancelled mismatched guest")
	}
}

func TestSoloRecoverySkipsInFlightStop(t *testing.T) {
	s, rs, gw, db, row, _ := runningSoloSnapshot(t)
	live, peer := soloRecoveryPeer(s, rs, db)
	ctx := t.Context()
	var stops atomic.Int32
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	// The gateway has received the request but has not stopped the guest.
	gw.OnStop = func() {
		if stops.Add(1) == 1 {
			select {
			case <-gate:
			case <-ctx.Done():
			}
		}
	}
	if _, err := s.Stop(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stop delayed before handling", func() bool { return stops.Load() == 1 })
	peer.RetryRecoveryCleanup(ctx)
	if n := stops.Load(); n != 1 {
		t.Fatalf("peer replayed the in-flight stop %d times", n-1)
	}
	if _, err := live.Resume(ctx, row.ID, row.UserID); err == nil {
		t.Fatal("resume accepted before the gateway completed the stop")
	}
	release()
	waitForSoloNotices(t, s, row, 1)
	if _, err := live.Resume(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitForSoloNotices(t, live, row, 2)
	peer.RetryRecoveryCleanup(ctx)
	requireRunningSoloGuest(t, live, peer, gw, row)
}

func TestSoloRecoverySweepDuringLiveResume(t *testing.T) {
	s, rs, gw, db, row, _ := stoppedSolo(t)
	live, peer := soloRecoveryPeer(s, rs, db)
	ctx := t.Context()
	var called atomic.Bool
	// A peer observes the old gateway state while Start is still in flight.
	gw.OnStart = func(_ sandboxgw.GWStartOptions) {
		called.Store(true)
		peer.RetryRecoveryCleanup(ctx)
	}
	if _, err := s.Resume(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitForSoloNotices(t, s, row, 1)
	if !called.Load() {
		t.Fatal("hook not called")
	}
	peer.RetryRecoveryCleanup(ctx)
	peer.RecoverSoloSandboxes(ctx)
	live.RestoreQueuedTurns()
	requireRunningSoloGuest(t, live, peer, gw, row)
}

func TestSoloRecoveryCrashBeforeResumeAcknowledgement(t *testing.T) {
	s, rs, gw, db, row, box := stoppedSolo(t)
	ctx := t.Context()
	if ok, err := s.MarkSoloStarting(&row, time.Now()); !ok || err != nil {
		t.Fatalf("mark starting: %t, %v", ok, err)
	}
	// Simulate a process exit after RecordResumed but before RecordSoloRecovered.
	if _, _, err := rs.EnsureRunning(ctx, box.ID); err != nil {
		t.Fatal(err)
	}
	live, peer := soloRecoveryPeer(s, rs, db)
	peer.ReconcileOnStartup(ctx, nil)
	live.ReconcileSandboxReferences()
	for i := 0; i < 3; i++ {
		peer.RetryRecoveryCleanup(ctx)
		peer.RecoverSoloSandboxes(ctx)
		peer.ReleaseVanishedSoloSandboxes(ctx)
		live.RestoreQueuedTurns()
	}
	requireRunningSoloGuest(t, live, peer, gw, row)
	guest, err := peer.Get(box.ID)
	if err != nil || guest.RecoveryPhase != models.SandboxRecoveryPhaseResumed {
		t.Fatalf("missing resume acknowledgement: %+v, %v", guest, err)
	}
}

func TestSoloRecoveryInterruptedStartNeedsReconnect(t *testing.T) {
	for _, observed := range []models.SandboxGatewayStatus{models.SandboxGatewayStopped, models.SandboxGatewayRunning} {
		t.Run(string(observed), func(t *testing.T) {
			s, rs, gw, db, row, box := stoppedSolo(t)
			ctx := t.Context()
			if ok, err := s.MarkSoloStarting(&row, time.Now()); err != nil || !ok {
				t.Fatalf("mark starting: %t, %v", ok, err)
			}
			if err := db.Model(&box).Update("status", models.SandboxStatusResuming).Error; err != nil {
				t.Fatal(err)
			}
			// The old process exited before it could record the result of Start.
			gw.SetStatus(box.Name, string(observed))
			live, peer := soloRecoveryPeer(s, rs, db)
			peer.RetryRecoveryCleanup(ctx)
			if current, err := live.Load(row.ID); err != nil || current.Status != models.SoloStatusStarting {
				t.Fatalf("probe settled the resume before reconnect: %+v, %v", current, err)
			}
			peer.RecoverSoloSandboxes(ctx)
			requireRunningSoloGuest(t, live, peer, gw, row)
		})
	}
}

func TestSoloRecoverySkipsResumeWaitingForResident(t *testing.T) {
	s, rs, gw, db, row, box := stoppedSolo(t)
	live, peer := soloRecoveryPeer(s, rs, db)
	ctx := t.Context()
	unlock, err := rs.LockRecovery(ctx, box.ID)
	if err != nil {
		t.Fatal(err)
	}
	unblock := sync.OnceFunc(unlock)
	defer unblock()
	var starts atomic.Int32
	gw.OnStart = func(sandboxgw.GWStartOptions) { starts.Add(1) }
	if _, err := s.Resume(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	peer.RecoverSoloSandboxes(ctx)
	if starts.Load() != 0 {
		t.Fatal("peer took over a live worker before Start")
	}
	unblock()
	waitForSoloNotices(t, s, row, 1)
	requireRunningSoloGuest(t, live, peer, gw, row)
	if n := starts.Load(); n != 1 {
		t.Fatalf("Start called %d times, want one", n)
	}
}

func TestSoloInterruptedResumeGatewayOutage(t *testing.T) {
	s, rs, gw, db, row, box := stoppedSolo(t)
	ctx := t.Context()
	if ok, err := s.MarkSoloStarting(&row, time.Now()); !ok || err != nil {
		t.Fatalf("mark starting: %t, %v", ok, err)
	}
	// A missing gateway record does not confirm a lost provider snapshot.
	if err := rs.Manager().DestroyByName(ctx, box.Name); err != nil {
		t.Fatal(err)
	}
	live, peer := soloRecoveryPeer(s, rs, db)
	peer.RecoverSoloSandboxes(ctx)
	if got, err := live.Load(row.ID); err != nil || got.Status != models.SoloStatusStarting || got.SandboxID != box.ID {
		t.Fatalf("gateway 404 settled the resume: %+v, %v", got, err)
	}
	gw.SetStatus(box.Name, string(models.SandboxObservationStopped))
	peer.RecoverSoloSandboxes(ctx)
	requireRunningSoloGuest(t, live, peer, gw, row)
}
