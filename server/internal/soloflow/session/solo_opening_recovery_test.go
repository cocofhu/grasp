package session

import (
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func TestSoloStartupDuringLiveRestart(t *testing.T) {
	s, residents, _, db, row, _ := stoppedSolo(t)
	ctx := t.Context()
	other := NewSandboxService(db, residents.Manager(), nil, nil, SandboxOptions{Max: 2}, ledgertest.Writer(db))
	restarted := NewSoloService(db, other, s.agents, s.projects)
	s.sbx = &beforeSoloOperation{SoloResidents: s.sbx, beforeOpen: func() {
		other.ReconcileOnStartup(ctx, nil)
		restarted.ReconcileSandboxReferences()
		restarted.RestoreQueuedTurns()
	}}
	view, err := s.Restart(ctx, row.ID, row.UserID)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "original restart to complete", func() bool {
		current, err := s.Load(row.ID)
		return err == nil && current.Status == models.SoloStatusRunning && current.SandboxID == view.SandboxID && current.Restarts == 1
	})
}

func TestSoloStartupRetriesReadFailure(t *testing.T) {
	s, _, _, db, row, _ := stoppedSolo(t)
	ctx := t.Context()
	if err := s.releaseInactive(ctx, &row); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSoloRestart(ctx, &row, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	next := NewSoloService(db, s.sbx, s.agents, s.projects)
	failed := false
	if err := db.Callback().Query().Before("gorm:query").Register("fail-startup-read", func(q *gorm.DB) {
		if _, ok := q.Statement.Dest.(*[]models.SoloSession); ok && !failed {
			failed = true
			_ = q.AddError(errors.New("offline"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	next.ReconcileSandboxReferences()
	if current, err := next.Load(row.ID); !failed || err != nil || current.Status != models.SoloStatusStarting {
		t.Fatalf("startup read did not fail as expected: %+v, %v", current, err)
	}
	next.RestoreQueuedTurns()
	if current, err := next.Load(row.ID); err != nil || current.Status != models.SoloStatusError || current.Error == "" {
		t.Fatalf("missed interrupted restart: %+v, %v", current, err)
	}
}

func TestSoloInterruptedAfterAdmission(t *testing.T) {
	s, residents, _, db, row, _ := stoppedSolo(t)
	ctx := t.Context()
	box := models.Sandbox{Name: "reserved", ThreadID: row.ID, Profile: row.AgentName,
		Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusCreating, RecoveryPhase: models.SandboxRecoveryPhasePreparing}
	if err := s.releaseInactive(ctx, &row); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&box).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&row).Updates(map[string]any{"sandbox_id": box.ID, "status": models.SoloStatusStarting, "restarts": 1}).Error; err != nil {
		t.Fatal(err)
	}
	done, err := sandboxops.SoloLaunch(db, box.Name).Track(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	residents.ReconcileOnStartup(ctx, nil)
	if live, err := residents.Get(box.ID); err != nil || live.CleanupPending || live.Status != models.SandboxStatusCreating {
		t.Fatalf("removed active reservation: %+v, %v", live, err)
	}
	// No gateway request was sent. The periodic pass must also recover
	// a launch whose owner disappeared after the startup scan.
	done()
	residents.RecoverSoloSandboxes(ctx)
	if capacity, err := residents.Capacity(); err != nil || capacity.Used != 0 {
		t.Fatalf("interrupted preparation still holds capacity: %+v, %v", capacity, err)
	}
	if current, err := s.Load(row.ID); err != nil || current.Status != models.SoloStatusError || current.SandboxID != 0 {
		t.Fatalf("session still bound: %+v, %v", current, err)
	}
}

func TestSoloCloseWhileGatewayIDPending(t *testing.T) {
	for _, mode := range []string{"peer sweep", "failed name save"} {
		t.Run(mode, func(t *testing.T) {
			checkCloseWhileGatewayIDPending(t, mode)
		})
	}
}

func checkCloseWhileGatewayIDPending(t *testing.T, mode string) {
	t.Helper()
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
	var guest string
	waitFor(t, "guest awaiting ACP", func() bool {
		guests, err := gateway.Client().List(ctx)
		if err != nil || len(guests) != 1 {
			return false
		}
		guest = guests[0].ID
		return true
	})
	exec := func(sql string) {
		t.Helper()
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	peer := NewSandboxService(db, residents.Manager(), nil, nil, SandboxOptions{Max: 2}, ledgertest.Writer(db))
	if mode == "peer sweep" {
		exec("CREATE TRIGGER offline BEFORE UPDATE OF cleanup_pending ON sandboxes BEGIN SELECT RAISE(ABORT, 'offline'); END")
		if _, err := s.Close(ctx, view.ID, "alice"); err == nil {
			t.Fatal("expected cleanup write failure")
		}
		exec("DROP TRIGGER offline")
		peer.RetryRecoveryCleanup(ctx)
	} else {
		if _, err := s.Close(ctx, view.ID, "alice"); err != nil {
			t.Fatal(err)
		}
		exec("CREATE TRIGGER offline BEFORE UPDATE OF name ON sandboxes BEGIN SELECT RAISE(ABORT, 'offline'); END")
		gateway.FailDelete = true
	}
	peer.ReconcileOnStartup(ctx, nil)
	box, err := residents.Get(view.SandboxID)
	if err != nil || box.Name == guest || !box.CleanupPending || !gateway.Has(guest) {
		t.Fatalf("lost in-flight reservation: %+v, %v", box, err)
	}
	unblock()
	waitFor(t, "launch worker to finish", func() bool {
		active, err := sandboxops.SoloLaunch(db, box.Name).Active(ctx)
		return err == nil && !active
	})
	if mode == "failed name save" {
		exec("DROP TRIGGER offline")
		gateway.FailDelete = false
		gateway.FailList = true
		peer.RetryRecoveryCleanup(ctx)
		if _, err := residents.Get(box.ID); err != nil || !gateway.Has(guest) {
			t.Fatal("discarded correlation on list failure")
		}
		gateway.FailList = false
	}
	residents.RetryRecoveryCleanup(ctx)
	if _, err := residents.Get(box.ID); err == nil || gateway.Has(guest) {
		t.Fatal("cleanup missed the actual gateway guest or reservation")
	}
}

func TestSoloLateResumeAfterSecondResume(t *testing.T) {
	s, _, _, _, first, _ := stoppedSolo(t)
	tick := time.Now()
	if ok, err := s.MarkSoloStarting(&first, tick); err != nil || !ok {
		t.Fatalf("first resume: %v, %v", ok, err)
	}
	if !s.MarkResidentReady(&first) {
		t.Fatal("recovery hook did not publish running")
	}
	s.ConfirmManualSandboxStop(first.SandboxID)
	second, err := s.Load(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.MarkSoloStarting(second, tick); err != nil || !ok {
		t.Fatalf("second resume: %v, %v", ok, err)
	}
	if _, err := s.SaveUserMessage(first.ID, solo.UserTurn{ID: "queued", Text: "queued"}, tick.Add(time.Second), nil); err != nil {
		t.Fatal(err)
	}
	s.CompleteResume(&first, true)
	if s.MarkResidentReady(&first) {
		t.Fatal("stale readiness completed the next resume")
	}
	s.RecordResumeFailure(&first, "obsolete failure")
	if current, err := s.Load(first.ID); err != nil || current.Status != models.SoloStatusStarting || current.ResumeContextPending {
		t.Fatalf("old result overwrote next resume: %+v, %v", current, err)
	}
	s.RecordResumeFailure(second, "current failure")
	if current, err := s.Load(first.ID); err != nil || current.Status != models.SoloStatusStopped || current.Error != "current failure" {
		t.Fatalf("missed current resume failure: %+v, %v", current, err)
	}
}
