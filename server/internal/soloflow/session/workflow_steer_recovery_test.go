package session

import (
	"errors"
	"reflect"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func steerUpdate(tx *gorm.DB) models.WorkflowTurnStatus {
	if _, ok := tx.Statement.Model.(*models.WorkflowTurn); !ok {
		return ""
	}
	switch dst := tx.Statement.Dest.(type) {
	case models.WorkflowTurn:
		return dst.Status
	case map[string]any:
		status, _ := dst["status"].(models.WorkflowTurnStatus)
		return status
	}
	return ""
}

func TestWorkflowUndeliveredSteer(t *testing.T) {
	for _, name := range []string{"begin-ack", "declined", "release-ack", "offline", "begin-offline", "restart", "cancel"} {
		t.Run(name, func(t *testing.T) { checkUndeliveredSteer(t, name) })
	}
}

func checkUndeliveredSteer(t *testing.T, name string) {
	t.Helper()
	acp, port := fakeACPServer(t)
	defer acp.Close()
	svc, _, _, db := newSoloFixture(t, port, 2)
	chat := &steerChat{gateChat: newGateChat(true), status: sandbox.SteerDeclined}
	t.Cleanup(chat.release)
	svc.SetChatterForTest(chat)
	row := openReadyWorkflow(t, svc, "steer-fault")
	svc.RestoreQueuedTurns()
	main := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "main"))
	waitFor(t, "main started", chat.started)
	tail := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "tail"))
	extra := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "extra"))
	fault := steerFault{name: name, begin: name == "begin-ack" || name == "begin-offline"}
	fault.inject(t, db)
	outcome, err := svc.SteerQueued(t.Context(), row.ID, row.UserID, extra)
	fault.check(t, outcome, err, len(chat.steered()))
	chat.release()
	waitFor(t, "drain queue", svc.findQueue(row.ID).Ready)
	fault.online.Store(true)
	if name == "cancel" {
		if err := svc.cancelWorkflowSession(t.Context(), row.ID); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{extra, tail} {
			waitForWorkflowStatus(t, svc, row.ID, id, models.WorkflowTurnStopped)
		}
		if got := chat.snapshot(); !reflect.DeepEqual(got, []string{"main"}) {
			t.Fatalf("dispatched after cancellation: %q", got)
		}
		return
	}
	if name == "restart" {
		svc = NewSoloService(db, svc.sbx, svc.agents, svc.projects)
		svc.SetChatterForTest(chat)
		svc.RestoreQueuedTurns()
	}
	for _, id := range []string{main, extra, tail} {
		saved, err := svc.WorkflowTurn(t.Context(), row.ID, id)
		if err != nil || saved == nil || saved.Status == models.WorkflowTurnSteering {
			t.Fatalf("unrecovered receipt %s: %+v, %v", id, saved, err)
		}
		waitForWorkflowStatus(t, svc, row.ID, id, models.WorkflowTurnSucceeded)
	}
	waitFor(t, "final drain", svc.findQueue(row.ID).Ready)
	svc.RestoreQueuedTurns()
	if got := chat.snapshot(); !reflect.DeepEqual(got, []string{"main", "extra", "tail"}) || svc.runtime.Deferred(row.ID) {
		t.Fatalf("wrong order or duplicate dispatch: %q", got)
	}
}

type steerFault struct {
	name         string
	begin        bool
	lost, online atomic.Bool
	failed       atomic.Int32
}

func (f *steerFault) inject(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register("lose-steer-ack", func(tx *gorm.DB) {
		status := steerUpdate(tx)
		if tx.RowsAffected == 1 && (f.begin && status == models.WorkflowTurnSteering || f.name == "release-ack" && status == models.WorkflowTurnQueued) && f.lost.CompareAndSwap(false, true) {
			_ = tx.AddError(errors.New("commit response lost"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("reject-release", func(tx *gorm.DB) {
		if steerUpdate(tx) == models.WorkflowTurnQueued && !f.online.Load() && (f.name == "offline" || f.name == "restart" || f.name == "cancel" || f.name == "declined" && f.failed.Load() == 0) {
			f.failed.Add(1)
			_ = tx.AddError(errors.New("cannot requeue"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Before("gorm:query").Register("reject-claim-read", func(tx *gorm.DB) {
		if f.name == "begin-offline" && f.lost.Load() && !f.online.Load() && tx.Statement.Table == "workflow_turns" {
			f.failed.Add(1)
			_ = tx.AddError(errors.New("cannot read claim"))
		}
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *steerFault) check(t *testing.T, outcome chatsession.SteerOutcome, err error, deliveries int) {
	t.Helper()
	lost, failures := f.lost.Load(), f.failed.Load()
	if lost != (f.begin || f.name == "release-ack") || (failures > 0) != (f.name != "begin-ack" && f.name != "release-ack") {
		t.Fatalf("fault not exercised: lost=%v failures=%d", lost, failures)
	}
	want, calls := chatsession.SteerOutcomeQueued, 1
	if f.begin {
		want, calls = chatsession.SteerOutcomeNext, 0
	}
	if err != nil || outcome != want || deliveries != calls {
		t.Fatalf("steer outcome=%s deliveries=%d err=%v, want %s and %d", outcome, deliveries, err, want, calls)
	}
}
