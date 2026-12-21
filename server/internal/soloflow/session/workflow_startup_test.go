package session

import (
	"errors"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
)

func TestWorkflowRestoreWaitsForSessionReady(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, old, "workflow-reconnect")
	acceptWorkflowReceipt(t, old, row, "queued")
	if err := db.Model(&row).Update("status", models.SoloStatusStarting).Error; err != nil {
		t.Fatal(err)
	}
	// A running snapshot still needs a durable reconnect acknowledgement.
	guest := &models.Sandbox{ID: row.SandboxID}
	if err := db.Model(guest).Update("recovery_kind", models.SandboxRecoveryKindSnapshot).Error; err != nil {
		t.Fatal(err)
	}
	restarted := NewSoloService(db, old.sbx, old.agents, old.projects)
	chat := newGateChat(false)
	restarted.SetChatterForTest(chat)
	restarted.RestoreQueuedTurns()
	if !restarted.runtime.Deferred(row.ID) || chat.count() != 0 {
		t.Fatal("claimed a queued receipt before the session was ready")
	}
	if err := db.Model(guest).Update("recovery_phase", models.SandboxRecoveryPhaseResumed).Error; err != nil {
		t.Fatal(err)
	}
	restarted.onSandboxRecovered(row.SandboxID)
	waitForWorkflowStatus(t, restarted, row.ID, "queued", models.WorkflowTurnSucceeded)
	if chat.count() != 1 {
		t.Fatalf("expected one delivery, got %d", chat.count())
	}
}

func TestWorkflowStartupScanRecovery(t *testing.T) {
	for _, trigger := range []string{"startup", "background", "receipt", "batch", "resident", "unrelated submission"} {
		t.Run(trigger, func(t *testing.T) { checkWorkflowStartupScan(t, trigger) })
	}
}

func checkWorkflowStartupScan(t *testing.T, trigger string) {
	t.Helper()
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, old, "workflow-recover")
	clean := openReadyWorkflow(t, old, "workflow-clean")
	acceptWorkflowReceipt(t, old, row, "queued")
	var scans atomic.Int32
	var online atomic.Bool
	if err := db.Callback().Query().Before("gorm:query").Register("interrupt-workflow-scan", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*[]models.WorkflowTurn); !ok {
			return
		}
		if scans.Add(1) <= 2 || (trigger != "startup" && !online.Load()) {
			_ = tx.AddError(errors.New("temporarily unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	restarted := NewSoloService(db, old.sbx, old.agents, old.projects)
	chat := newGateChat(false)
	restarted.SetChatterForTest(chat)
	restarted.RestoreQueuedTurns()
	input := workflowMessage(clean, "new")
	if trigger != "startup" {
		_, err := restarted.SubmitWorkflow(t.Context(), clean.ID, input)
		var coded *apperr.Error
		if !errors.As(err, &coded) || coded.Code != apperr.SessionRecovering || chat.count() != 0 {
			t.Fatalf("admitted input during failed scan: %v, calls=%d", err, chat.count())
		}
	}
	online.Store(true)
	var err error
	switch trigger {
	case "background":
		restarted.RestoreQueuedTurns()
		restarted.RestoreQueuedTurns()
	case "receipt":
		_, err = restarted.WorkflowTurn(t.Context(), row.ID, "queued")
	case "batch":
		_, err = restarted.WorkflowTurnStatuses(t.Context(), row.ID, *row.RunID, []string{"queued"})
	case "resident":
		restarted.retryDeferredRestores(clean.SandboxID)
	case "unrelated submission":
		_, err = restarted.SubmitWorkflow(t.Context(), clean.ID, input)
	}
	if err != nil || restarted.findQueue(row.ID) == nil {
		t.Fatalf("did not recover the original FIFO after %d scans: %v", scans.Load(), err)
	}
	// A duplicate submission after recovery must keep its stable receipt.
	id := submitWorkflowTestTurn(t, restarted, clean.ID, input)
	waitForWorkflowStatus(t, restarted, row.ID, "queued", models.WorkflowTurnSucceeded)
	waitForWorkflowStatus(t, restarted, clean.ID, id, models.WorkflowTurnSucceeded)
	if chat.count() != 2 {
		t.Fatalf("expected one delivery per FIFO, got %d", chat.count())
	}
}

func TestWorkflowCloseBeforeQueueRestore(t *testing.T) {
	for _, mode := range []string{"queued", "preparing", "running", "saved reply", "cleanup read failed"} {
		t.Run(mode, func(t *testing.T) { checkCloseBeforeRestore(t, mode, false) })
	}
	for _, mode := range []string{"queued", "preparing", "running"} {
		t.Run("resident gone/"+mode, func(t *testing.T) { checkCloseBeforeRestore(t, mode, true) })
	}
}

func checkCloseBeforeRestore(t *testing.T, mode string, residentGone bool) {
	t.Helper()
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, old, "workflow-close-recovery")
	const active = "prior"
	prepareInterruptedTurn(t, old, db, row, active, mode)
	svc := NewSoloService(db, old.sbx, old.agents, old.projects)
	chat := newGateChat(false)
	svc.SetChatterForTest(chat)
	if mode == "cleanup read failed" {
		var failed atomic.Bool
		if err := db.Callback().Query().Before("gorm:query").Register("interrupt-session-cleanup", func(tx *gorm.DB) {
			if _, ok := tx.Statement.Dest.(*[]models.WorkflowTurn); ok && failed.CompareAndSwap(false, true) {
				_ = tx.AddError(errors.New("temporarily unavailable"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		if err := svc.CloseWorkflow(t.Context(), row.ID); err == nil || !svc.runtime.Deferred(row.ID) {
			t.Fatalf("cleanup lost the retry after a failed scan: %v", err)
		}
	}
	// Engine startup can finish pending cancellations before FIFO restoration.
	if residentGone {
		svc.onSandboxGone(row.SandboxID)
	} else if err := svc.CloseWorkflow(t.Context(), row.ID); err != nil {
		t.Fatal(err)
	}
	svc.RestoreQueuedTurns()
	out, err := svc.workflowTurns.Find(t.Context(), row.ID, active)
	if err != nil || out == nil || out.ActiveSession != nil || svc.runtime.Deferred(row.ID) {
		t.Fatalf("receipt still owns the session: %+v, %v", out, err)
	}
	if mode == "saved reply" {
		if out.Status != models.WorkflowTurnSucceeded || out.Result == nil || out.Result.Text != "already delivered" {
			t.Fatalf("lost persisted reply: %+v", out)
		}
	} else if out.Status != models.WorkflowTurnStopped {
		t.Fatalf("interrupted turn left in %s", out.Status)
	}
	unsent := mode == "queued" || mode == "preparing"
	if out.Result == nil || out.Result.UserStopped || out.Result.NotDispatched != unsent {
		t.Fatalf("lost dispatch evidence during cleanup: %+v", out.Result)
	}
	if _, err := svc.Restart(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ready after restart", func() bool {
		r, err := svc.Load(row.ID)
		return err == nil && r.Status == models.SoloStatusRunning
	})
	input := workflowMessage(row, "retry")
	input.StateRunID = 2
	id := submitWorkflowTestTurn(t, svc, row.ID, input)
	waitForWorkflowStatus(t, svc, row.ID, id, models.WorkflowTurnSucceeded)
	if chat.count() != 1 {
		t.Fatalf("expected only the new visit to run, got %d calls", chat.count())
	}
}

func prepareInterruptedTurn(t *testing.T, old *SoloService, db *gorm.DB, row models.SoloSession, active, mode string) {
	t.Helper()
	acceptWorkflowReceipt(t, old, row, active)
	saved, err := old.WorkflowTurn(t.Context(), row.ID, active)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "preparing" {
		if ok, err := old.workflowTurns.Claim(t.Context(), row.ID, saved.Scope()); !ok || err != nil {
			t.Fatalf("claim: %t, %v", ok, err)
		}
	} else if mode != "queued" {
		if ok, err := old.workflowTurns.Start(t.Context(), row.ID, active); !ok || err != nil {
			t.Fatalf("start: %t, %v", ok, err)
		}
		if err := db.Create(&models.SoloMessage{ID: active, SessionID: row.ID, Role: models.SoloMessageRoleUser, Content: active}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if mode == "saved reply" {
		if err := db.Create(&models.SoloMessage{ID: "reply:" + active, SessionID: row.ID, Role: models.SoloMessageRoleAssistant,
			Content: "already delivered", Status: models.SoloMessageStatusOK}).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestWorkflowRecoveryDuringSoloScanOutage(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, old, "waiting-workflow")
	clean := openReadyWorkflow(t, old, "new-workflow")
	acceptWorkflowReceipt(t, old, row, "queued")
	recoverStorage := injectSoloRestoreFailure(t, db, "scan")
	restarted := NewSoloService(db, old.sbx, old.agents, old.projects)
	chat := newGateChat(false)
	restarted.SetChatterForTest(chat)
	restarted.RestoreQueuedTurns()
	if !restarted.runtime.SoloRecoveryPending("ordinary") || restarted.runtime.Deferred("ordinary") {
		t.Fatal("an incomplete scan must gate Solo admission without waking idle sessions")
	}
	id := submitWorkflowTestTurn(t, restarted, clean.ID, workflowMessage(clean, "new"))
	waitForWorkflowStatus(t, restarted, row.ID, "queued", models.WorkflowTurnSucceeded)
	waitForWorkflowStatus(t, restarted, clean.ID, id, models.WorkflowTurnSucceeded)
	recoverStorage()
	restarted.RestoreQueuedTurns()
	if restarted.runtime.SoloRecoveryPending("ordinary") || chat.count() != 2 {
		t.Fatalf("Solo recovery affected independent workflow delivery, calls=%d", chat.count())
	}
}
