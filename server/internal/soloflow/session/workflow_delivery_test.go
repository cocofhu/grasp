package session

import (
	"errors"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/reporting"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func TestWorkflowSubscriptionKeepsOwnerOnReadFailure(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 2)
	row := openReadyWorkflow(t, old, "subscription-owner")
	solo := NewSoloService(db, old.sbx, old.agents, old.projects)
	chat := newGateChat(false)
	solo.SetChatterForTest(chat)
	solo.RestoreQueuedTurns()
	var reads atomic.Int32
	if err := db.Callback().Query().Before("gorm:query").Register("interrupt-owner-read", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*models.SoloSession); ok && reads.Add(1) == 2 {
			_ = tx.AddError(errors.New("transient owner read failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, unsub, err := solo.Subscribe(row.ID, row.UserID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()
	if reads.Load() < 2 {
		t.Fatal("the owner read fault was not injected")
	}
	turn := submitWorkflowTestTurn(t, solo, row.ID, workflowMessage(row, "next"))
	waitForWorkflowStatus(t, solo, row.ID, turn, models.WorkflowTurnSucceeded)
	if chat.count() != 1 {
		t.Fatal("workflow receipt did not reach its worker exactly once")
	}
}

func TestWorkflowAcceptanceLostAck(t *testing.T) {
	for _, recheckFails := range []bool{false, true} {
		acp, port := fakeACPServer(t)
		t.Cleanup(acp.Close)
		svc, _, _, db := newSoloFixture(t, port, 2)
		chat := newGateChat(false)
		svc.SetChatterForTest(chat)
		row := openReadyWorkflow(t, svc, "acceptance-lost-ack")
		svc.RestoreQueuedTurns()
		var committed, interrupted atomic.Bool
		if err := db.Callback().Create().After("gorm:create").Register("lost-accept-ack", func(tx *gorm.DB) {
			if _, ok := tx.Statement.Dest.(*models.WorkflowTurn); ok && tx.RowsAffected == 1 && committed.CompareAndSwap(false, true) {
				if err := tx.Statement.ConnPool.(gorm.TxCommitter).Commit(); err != nil {
					t.Fatal(err)
				}
				_ = tx.AddError(errors.New("response lost after commit"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.Callback().Query().Before("gorm:query").Register("lost-accept-read", func(tx *gorm.DB) {
			if _, ok := tx.Statement.Dest.(*models.WorkflowTurn); ok && recheckFails && committed.Load() && interrupted.CompareAndSwap(false, true) {
				_ = tx.AddError(errors.New("recheck failed"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		in := workflowMessage(row, "first")
		id, err := svc.SubmitWorkflow(t.Context(), row.ID, in)
		if !committed.Load() || interrupted.Load() != recheckFails || (err != nil) != recheckFails {
			t.Fatalf("commit=%v, interrupted=%v: %v", committed.Load(), interrupted.Load(), err)
		}
		found, err := svc.SubmittedWorkflowID(t.Context(), row.ID, *row.RunID, in.RequestID)
		if err != nil || found == "" || id != "" && id != found {
			t.Fatalf("lookup %q, %v", found, err)
		}
		waitForWorkflowStatus(t, svc, row.ID, found, models.WorkflowTurnSucceeded)
		if retry := submitWorkflowTestTurn(t, svc, row.ID, in); retry != found {
			t.Fatal("unstable request id")
		}
		svc.RestoreQueuedTurns()
		waitFor(t, "queue drained", svc.findQueue(row.ID).Ready)
		if chat.count() != 1 || svc.runtime.Deferred(row.ID) {
			t.Fatalf("dispatches=%d", chat.count())
		}
	}
}

func TestWorkflowSteerWriteRecovery(t *testing.T) {
	for _, mode := range []string{"poll", "restart", "offline"} {
		t.Run(mode, func(t *testing.T) {
			acp, port := fakeACPServer(t)
			defer acp.Close()
			svc, _, _, db := newSoloFixture(t, port, 2)
			chat := &steerChat{gateChat: newGateChat(true), status: sandbox.SteerDelivered}
			t.Cleanup(chat.release)
			svc.SetChatterForTest(chat)
			row := openReadyWorkflow(t, svc, "deferred-steer")
			svc.RestoreQueuedTurns()
			var failures atomic.Int32
			if err := db.Callback().Update().Before("gorm:update").Register("reject-join", func(tx *gorm.DB) {
				v, ok := tx.Statement.Dest.(models.WorkflowTurn)
				if ok && v.Result != nil && v.Result.JoinedTurnID != "" && (mode == "offline" && failures.Load() < 4 || v.Status == models.WorkflowTurnJoined && failures.Load() < 3) {
					failures.Add(1)
					_ = tx.AddError(errors.New("join settlement unavailable"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			main := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "main"))
			waitFor(t, "agent", chat.started)
			extra := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "extra"))
			result, err := svc.SteerQueued(t.Context(), row.ID, row.UserID, extra)
			if err != nil || result != chatsession.SteerOutcomeJoined {
				t.Fatalf("steer %s: %v", result, err)
			}
			waitFor(t, "drain queue", svc.findQueue(row.ID).Ready)
			if mode == "restart" {
				svc = NewSoloService(db, svc.sbx, svc.agents, svc.projects)
				svc.SetChatterForTest(chat)
				svc.RestoreQueuedTurns()
			}
			receipt := waitForWorkflowStatus(t, svc, row.ID, extra, models.WorkflowTurnJoined)
			waitForWorkflowStatus(t, svc, row.ID, main, models.WorkflowTurnSucceeded)
			if failures.Load() < 3 || receipt.Result == nil || receipt.Result.JoinedTurnID != main || len(chat.steered()) != 1 || chat.count() != 1 || svc.runtime.Deferred(row.ID) {
				t.Fatalf("lost or repeated steer: %d failures, %+v", failures.Load(), receipt.Result)
			}
		})
	}
}

func TestWorkflowContextCommandsDoNotDispatch(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	svc, _, _, _ := newSoloFixture(t, port, 2)
	chat := newGateChat(false)
	svc.SetChatterForTest(chat)
	row := openReadyWorkflow(t, svc, "local-commands")
	for _, cmd := range []string{"/compact", "/new"} {
		in := workflowMessage(row, cmd)
		in.Instruction = "private context"
		turn := submitWorkflowTestTurn(t, svc, row.ID, in)
		receipt := waitForWorkflowStatus(t, svc, row.ID, turn, models.WorkflowTurnSucceeded)
		if receipt.Result == nil || !receipt.Result.NotDispatched || chat.count() != 0 {
			t.Fatalf("command %s consumed the first delivery", cmd)
		}
	}
}

func TestWorkflowLedgerAttribution(t *testing.T) {
	acp, port := fakeACPServerFrames(t, map[string]any{
		"type": "prompt_done", "stopReason": "end_turn",
		"usage": map[string]any{"fixture": map[string]any{"inputTokens": 7, "outputTokens": 3}},
	})
	defer acp.Close()
	svc, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, svc, "workflow-usage")
	if err := db.Model(&models.Run{}).Where("id=?", *row.RunID).Update("workflow_id", "sample-workflow").Error; err != nil {
		t.Fatal(err)
	}
	turn := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "hello"))
	receipt := waitForWorkflowStatus(t, svc, row.ID, turn, models.WorkflowTurnSucceeded)
	var entry ledgertest.Event
	waitFor(t, "workflow ledger", func() bool { return ledgertest.FirstEvent(db, &entry) == nil })
	if entry.Source != models.TokenLedgerSourceWorkflow || entry.WorkflowID != "sample-workflow" || entry.RunID != receipt.RunID || entry.NodeID != receipt.NodeID || entry.InputTokens != 7 || entry.OutputTokens != 3 {
		t.Fatalf("wrong attribution: %+v", entry)
	}
	stats, err := reporting.New(db).GlobalTokenStats(t.Context(), reporting.GlobalTokenStatsQuery{Timezone: "UTC", Window: reporting.TokenStatsWindowAll})
	if err != nil || stats.KPI.Total != 10 || stats.KPI.WorkflowTotal != 10 || stats.KPI.SoloTotal != 0 || stats.KPI.RunCount != 1 {
		t.Fatalf("stats %+v, %v", stats.KPI, err)
	}
}

func TestWorkflowDelayedStopCannotHitNextTurn(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	svc, _, _, _ := newSoloFixture(t, port, 2)
	chat := newGateChat(true)
	t.Cleanup(chat.release)
	svc.SetChatterForTest(chat)
	row := openReadyWorkflow(t, svc, "delayed-stop")
	active := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "active"))
	waitFor(t, "running", chat.started)
	target := models.WorkflowTurnScope{RunID: *row.RunID, NodeID: "clarify", StateRunID: 1, TurnID: active}
	stale := target
	stale.TurnID = "earlier"
	if err := svc.CancelWorkflowTurn(stale.WithContext(t.Context()), row.ID, false); err == nil {
		t.Fatal("accepted stop for previous turn")
	}
	stale = target
	stale.StateRunID++
	if err := svc.CancelWorkflowTurn(stale.WithContext(t.Context()), row.ID, false); err == nil {
		t.Fatal("accepted stop for other visit")
	}
	live := waitForWorkflowStatus(t, svc, row.ID, active, models.WorkflowTurnRunning)
	if live.Result != nil && live.Result.UserStopped {
		t.Fatal("stale stop affected current worker")
	}
	if err := svc.CancelWorkflowTurn(target.WithContext(t.Context()), row.ID, false); err != nil {
		t.Fatal(err)
	}
	stopped := waitForWorkflowStatus(t, svc, row.ID, active, models.WorkflowTurnStopped)
	if stopped.Result == nil || !stopped.Result.UserStopped {
		t.Fatal("stop not durable")
	}
}
