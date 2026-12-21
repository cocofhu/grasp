package session

import (
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func TestSoloPeerRecoversRestartBegunAfterStartup(t *testing.T) {
	live, residents, _, db, row, _ := stoppedSolo(t)
	ctx := t.Context()
	peer := NewSandboxService(db, residents.Manager(), nil, nil, SandboxOptions{Max: 2}, ledgertest.Writer(db))
	worker := NewSoloService(db, peer, live.agents, live.projects)
	live.ReconcileSandboxReferences()
	live.RestoreQueuedTurns()

	if err := worker.releaseInactive(ctx, &row); err != nil {
		t.Fatal(err)
	}
	done, err := sandboxops.SoloRestart(db, row.ID, row.Restarts+1).Track(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if err := worker.SaveSoloRestart(ctx, &row, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	live.RestoreQueuedTurns()
	if current, err := live.Load(row.ID); err != nil || current.Status != models.SoloStatusStarting {
		t.Fatalf("interrupted a live restart: %+v, %v", current, err)
	}
	// The worker disappeared before admission. No instance restarts.
	done()
	live.RestoreQueuedTurns()
	if current, err := live.Load(row.ID); err != nil || current.Status != models.SoloStatusError || current.Error == "" {
		t.Fatalf("missed interrupted restart: %+v, %v", current, err)
	}
	if _, err := live.Restart(ctx, row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "replacement running", func() bool {
		current, err := live.Load(row.ID)
		return err == nil && current.Status == models.SoloStatusRunning && current.Restarts == 2
	})
}

func TestSoloPeerRepairsLostReadyWrite(t *testing.T) {
	gate := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(gate) })
	acp, port := fakeACPServerWithConnectGate(t, gate)
	t.Cleanup(acp.Close)
	defer unblock()
	s, residents, gateway, db := newSoloFixture(t, port, 2)
	ctx := t.Context()
	view, err := s.Create(ctx, "alice", SoloCreateInput{AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "guest awaiting ACP", func() bool {
		guests, err := gateway.Client().List(ctx)
		return err == nil && len(guests) == 1
	})
	box, err := residents.Get(view.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	peer := NewSandboxService(db, residents.Manager(), nil, nil, SandboxOptions{Max: 2}, ledgertest.Writer(db))
	live := NewSoloService(db, peer, s.agents, s.projects)
	peer.ReconcileOnStartup(ctx, nil)
	live.ReconcileSandboxReferences()
	live.RestoreQueuedTurns()
	if current, err := live.Load(view.ID); err != nil || current.Status != models.SoloStatusStarting {
		t.Fatalf("reported ready before ACP connected: %+v, %v", current, err)
	}
	if err := db.Exec("CREATE TRIGGER offline BEFORE UPDATE OF status ON solo_sessions BEGIN SELECT RAISE(ABORT, 'offline'); END").Error; err != nil {
		t.Fatal(err)
	}
	unblock()
	waitFor(t, "launch callback to finish", func() bool {
		active, err := sandboxops.SoloLaunch(db, box.Name).Active(ctx)
		return err == nil && !active
	})
	if err := db.Exec("DROP TRIGGER offline").Error; err != nil {
		t.Fatal(err)
	}
	guest, err := peer.Get(box.ID)
	if err != nil || guest.Status != models.SandboxStatusRunning || !gateway.Has(guest.Name) {
		t.Fatalf("guest did not start: %+v, %v", guest, err)
	}
	if current, err := live.Load(view.ID); err != nil || current.Status != models.SoloStatusStarting {
		t.Fatalf("ready write unexpectedly succeeded: %+v, %v", current, err)
	}
	live.RestoreQueuedTurns()
	if current, err := live.Load(view.ID); err != nil || current.Status != models.SoloStatusRunning || current.SandboxID != box.ID {
		t.Fatalf("lost ready callback: %+v, %v", current, err)
	}
}

func TestSoloPeriodicRecoveryLeavesResumeToWorker(t *testing.T) {
	s, _, _, db, row, box := stoppedSolo(t)
	if ok, err := s.MarkSoloStarting(&row, time.Now()); err != nil || !ok {
		t.Fatalf("resume: %v, %v", ok, err)
	}
	// The guest is back but the resume worker is still reconnecting.
	if err := db.Model(&box).Update("status", models.SandboxStatusRunning).Error; err != nil {
		t.Fatal(err)
	}
	s.RestoreQueuedTurns()
	if current, err := s.Load(row.ID); err != nil || current.Status != models.SoloStatusStarting {
		t.Fatalf("completed a pending resume: %+v, %v", current, err)
	}
}
