package session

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

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
)

func TestWorkflowClaimFailureKeepsFIFO(t *testing.T) {
	for _, tc := range []struct {
		name      string
		target    models.WorkflowTurnStatus
		failures  int32
		committed bool
	}{
		{"claim", models.WorkflowTurnPreparing, 1, false},
		{"dispatch", models.WorkflowTurnRunning, 1, false},
		{"lost claim acknowledgement", models.WorkflowTurnPreparing, 1, true},
		{"exhausted", models.WorkflowTurnPreparing, 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acp, port := fakeACPServer(t)
			defer acp.Close()
			svc, _, _, db := newSoloFixture(t, port, 4)
			var failures atomic.Int32
			fail := func(tx *gorm.DB) {
				values, ok := tx.Statement.Dest.(map[string]any)
				if ok && values["status"] == tc.target && failures.Load() < tc.failures {
					failures.Add(1)
					_ = tx.AddError(errors.New("transient receipt write failure"))
				}
			}
			callback := db.Callback().Update().Before("gorm:update")
			if tc.committed {
				callback = db.Callback().Update().After("gorm:commit_or_rollback_transaction")
			}
			if err := callback.Register("reject-receipt", fail); err != nil {
				t.Fatal(err)
			}
			agent := newGateChat(false)
			svc.SetChatterForTest(agent)
			row := openReadyWorkflow(t, svc, "claim-retry")
			first := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "first"))
			second := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "second"))
			waitForWorkflowStatus(t, svc, row.ID, second, models.WorkflowTurnSucceeded)
			saved, err := svc.WorkflowTurn(t.Context(), row.ID, first)
			if err != nil || saved == nil || failures.Load() != tc.failures {
				t.Fatalf("injected failures=%d, %v", failures.Load(), err)
			}
			if tc.failures == 3 {
				if saved.Status != models.WorkflowTurnFailed || saved.Result == nil || !saved.Result.NotDispatched || !slices.Equal(agent.snapshot(), []string{"second"}) {
					t.Fatal("exhausted reservation was stranded or dispatched")
				}
				return
			}
			if saved.Status != models.WorkflowTurnSucceeded || !slices.Equal(agent.snapshot(), []string{"first", "second"}) {
				t.Fatalf("first receipt %s, Agent received %v", saved.Status, agent.snapshot())
			}
		})
	}
}

// Lose the acknowledgement after the conditional update commits.
func loseWorkflowAck(t *testing.T, db *gorm.DB, target models.WorkflowTurnStatus) *atomic.Bool {
	t.Helper()
	var committed atomic.Bool
	err := db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register("lose-receipt-ack", func(tx *gorm.DB) {
		values, ok := tx.Statement.Dest.(map[string]any)
		if ok && values["status"] == target && tx.RowsAffected == 1 && committed.CompareAndSwap(false, true) {
			_ = tx.AddError(errors.New("lost acknowledgement"))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return &committed
}

// Don't let the test poll the receipt until the worker has made the failing reads.
func interruptWorkflowRecheck(t *testing.T, db *gorm.DB, target models.WorkflowTurnStatus, failures int32) <-chan struct{} {
	t.Helper()
	committed := loseWorkflowAck(t, db, target)
	var reads atomic.Int32
	done := make(chan struct{})
	err := db.Callback().Query().Before("gorm:query").Register("interrupt-receipt-check", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*models.WorkflowTurn); !ok || !committed.Load() {
			return
		}
		n := reads.Add(1)
		if n <= failures {
			_ = tx.AddError(errors.New("receipt temporarily unavailable"))
		}
		if n == failures {
			close(done)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return done
}

func TestWorkflowRechecksCommittedReceipt(t *testing.T) {
	for _, tc := range []struct {
		name     string
		target   models.WorkflowTurnStatus
		failures int32
	}{
		{"claim", models.WorkflowTurnPreparing, 1},
		{"dispatch", models.WorkflowTurnRunning, 2},
		{"claim exhausted", models.WorkflowTurnPreparing, 3},
		{"dispatch exhausted", models.WorkflowTurnRunning, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acp, port := fakeACPServer(t)
			defer acp.Close()
			svc, _, _, db := newSoloFixture(t, port, 4)
			done := interruptWorkflowRecheck(t, db, tc.target, tc.failures)
			agent := newGateChat(false)
			svc.SetChatterForTest(agent)
			row := openReadyWorkflow(t, svc, "recheck")
			first := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "first"))
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("worker did not recheck the committed write")
			}
			second := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "second"))
			waitForWorkflowStatus(t, svc, row.ID, second, models.WorkflowTurnSucceeded)
			if tc.failures == 3 {
				saved := waitForWorkflowStatus(t, svc, row.ID, first, models.WorkflowTurnFailed)
				if saved.Result == nil || !saved.Result.NotDispatched || !saved.Result.StartedAt.IsZero() || !slices.Equal(agent.snapshot(), []string{"second"}) {
					t.Fatalf("undelivered result=%+v, Agent received %v", saved.Result, agent.snapshot())
				}
				return
			}
			waitForWorkflowStatus(t, svc, row.ID, first, models.WorkflowTurnSucceeded)
			if got := agent.snapshot(); !slices.Equal(got, []string{"first", "second"}) {
				t.Fatalf("Agent received %v", got)
			}
		})
	}
}

func TestWorkflowRechecksOwnerAfterLostDispatchAck(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failures int32
	}{{"transient", 1}, {"exhausted", 3}} {
		t.Run(tc.name, func(t *testing.T) {
			acp, port := fakeACPServer(t)
			defer acp.Close()
			svc, _, _, db := newSoloFixture(t, port, 2)
			agent := newGateChat(false)
			svc.SetChatterForTest(agent)
			row := openReadyWorkflow(t, svc, "owner-recheck")
			committed := loseWorkflowAck(t, db, models.WorkflowTurnRunning)
			var reads atomic.Int32
			if err := db.Callback().Query().Before("gorm:query").Register("interrupt-owner-check", func(tx *gorm.DB) {
				if committed.Load() && tx.Statement.Table == "runs" && reads.Add(1) <= tc.failures {
					_ = tx.AddError(errors.New("run temporarily unavailable"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			id := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "original"))
			waitFor(t, "worker settled dispatch", svc.findQueue(row.ID).Ready)
			saved, err := svc.workflowTurns.Find(t.Context(), row.ID, id)
			if err != nil || saved == nil || saved.Result == nil {
				t.Fatalf("receipt=%+v err=%v", saved, err)
			}
			if tc.failures == 3 {
				if saved.Status != models.WorkflowTurnFailed || !saved.Result.NotDispatched || !saved.Result.StartedAt.IsZero() || agent.count() != 0 {
					t.Fatalf("exhausted owner reads: status=%s result=%+v calls=%d", saved.Status, saved.Result, agent.count())
				}
			} else if saved.Status != models.WorkflowTurnSucceeded || !slices.Equal(agent.snapshot(), []string{"original"}) {
				t.Fatalf("transient owner read: status=%s result=%+v calls=%d", saved.Status, saved.Result, agent.count())
			}
			if reads.Load() < tc.failures || svc.runtime.Deferred(row.ID) {
				t.Fatalf("owner reads=%d deferred=%t", reads.Load(), svc.runtime.Deferred(row.ID))
			}
		})
	}
}

func TestWorkflowEarlyStopRecoversFailedSettlement(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	svc, _, _, db := newSoloFixture(t, port, 2)
	agent := newGateChat(false)
	svc.SetChatterForTest(agent)
	row := openReadyWorkflow(t, svc, "stop-before-claim")
	svc.RestoreQueuedTurns()
	const id = "cancelled-input"
	acceptWorkflowReceipt(t, svc, row, id)
	saved, err := svc.workflowTurns.Find(t.Context(), row.ID, id)
	if err != nil || saved == nil {
		t.Fatalf("queued receipt: %+v, %v", saved, err)
	}
	scope := saved.Scope()
	if err := svc.workflowTurns.RequestStop(t.Context(), row.ID, id); err != nil {
		t.Fatal(err)
	}
	unavailable := errors.New("stop settlement unavailable")
	var offline atomic.Bool
	offline.Store(true)
	if err := db.Callback().Update().Before("gorm:update").Register("reject-stop", func(tx *gorm.DB) {
		if update, ok := tx.Statement.Dest.(models.WorkflowTurn); ok && update.Status == models.WorkflowTurnStopped && offline.Load() {
			_ = tx.AddError(unavailable)
		}
	}); err != nil {
		t.Fatal(err)
	}

	// The queue was cancelled between selecting this turn and entering the worker.
	chat := svc.runtime.Acquire(row.ID, true)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	stopped, err := chat.executeWorkflow(ctx, &soloTurn{ID: id, Text: id, Workflow: &scope})
	if !stopped || !errors.Is(err, unavailable) || !svc.runtime.Deferred(row.ID) {
		t.Fatalf("stop lost after settlement failure: stopped=%t, err=%v, deferred=%t", stopped, err, svc.runtime.Deferred(row.ID))
	}
	offline.Store(false)
	receipt, err := svc.WorkflowTurn(t.Context(), row.ID, id)
	if err != nil || receipt == nil || receipt.Status != models.WorkflowTurnStopped ||
		receipt.Result == nil || !receipt.Result.UserStopped || !receipt.Result.NotDispatched {
		t.Fatalf("receipt after recovery: %+v, %v", receipt, err)
	}
	if svc.runtime.Deferred(row.ID) || agent.count() != 0 {
		t.Fatal("stopped input was left for recovery or sent to the Agent")
	}
}

func TestWorkflowSettlementPreservesSavedReply(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failures int32
	}{{"transient", 1}, {"deferred", 3}, {"poll", 3}} {
		t.Run(tc.name, func(t *testing.T) {
			checkWorkflowSettlement(t, tc.name == "poll", tc.failures)
		})
	}
}

func checkWorkflowSettlement(t *testing.T, poll bool, failures int32) {
	t.Helper()
	acp, port := fakeACPServer(t)
	defer acp.Close()
	svc, _, _, db := newSoloFixture(t, port, 4)
	agent := newGateChat(false)
	svc.SetChatterForTest(agent)
	row := openReadyWorkflow(t, svc, "failed-settlement")
	if poll {
		svc.RestoreQueuedTurns()
	}
	var injected atomic.Int32
	if err := db.Callback().Update().Before("gorm:update").Register("reject-settlement", func(tx *gorm.DB) {
		update, ok := tx.Statement.Dest.(models.WorkflowTurn)
		if ok && update.Status == models.WorkflowTurnSucceeded && injected.Load() < failures {
			injected.Add(1)
			_ = tx.AddError(errors.New("settlement unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	first := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "first"))
	second := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "second"))
	waitFor(t, "worker is idle after settlement error", func() bool { return injected.Load() == failures && svc.findQueue(row.ID).Ready() })
	if failures == 3 {
		if !svc.runtime.Deferred(row.ID) {
			t.Fatal("unsettled receipt was not scheduled for recovery")
		}
		next, err := svc.workflowTurns.Find(t.Context(), row.ID, second)
		if err != nil || next.Status != models.WorkflowTurnQueued {
			t.Fatalf("lost queued input: %+v, %v", next, err)
		}
		if !poll {
			svc.RestoreQueuedTurns()
			svc.RestoreQueuedTurns()
		}
	}
	saved := waitForWorkflowStatus(t, svc, row.ID, first, models.WorkflowTurnSucceeded)
	waitForWorkflowStatus(t, svc, row.ID, second, models.WorkflowTurnSucceeded)
	reply, err := svc.WorkflowReply(t.Context(), row.ID, first)
	if err != nil || reply == nil || saved.ActiveSession != nil || saved.Result == nil || saved.Result.Text != reply.Content || !slices.Equal(agent.snapshot(), []string{"first", "second"}) {
		t.Fatalf("reply=%+v result=%+v calls=%v err=%v", reply, saved.Result, agent.snapshot(), err)
	}
}

type dispatchResident struct {
	SoloResidents
	prepare func() error
}

func (r dispatchResident) WaitReady(ctx context.Context, id uint, onStatus func(string)) error {
	if err := r.prepare(); err != nil {
		return err
	}
	return r.SoloResidents.WaitReady(ctx, id, onStatus)
}

func TestWorkflowBudgetStartsAfterPreparation(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	base, _, _, db := newSoloFixture(t, port, 4)
	row := openReadyWorkflow(t, base, "budget-start")
	origin := time.Now().UTC().Truncate(time.Second)
	var seconds atomic.Int64
	clock := db.Session(&gorm.Session{NowFunc: func() time.Time {
		return origin.Add(time.Duration(seconds.Load()) * time.Second)
	}})
	ready := make(chan struct{})
	release := sync.OnceFunc(func() { close(ready) })
	t.Cleanup(release)
	resident := dispatchResident{base.sbx, func() error {
		seconds.Store(50)
		<-ready
		return nil
	}}
	svc := NewSoloService(clock, resident, base.agents, base.projects)
	agent := newGateChat(true)
	t.Cleanup(agent.release)
	svc.SetChatterForTest(agent)
	id := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "budget"))
	waitForWorkflowStatus(t, svc, row.ID, id, models.WorkflowTurnPreparing)
	if agent.count() != 0 {
		t.Fatal("Agent called before sandbox became ready")
	}
	release()
	waitFor(t, "Agent after preparation", agent.started)
	live := waitForWorkflowStatus(t, svc, row.ID, id, models.WorkflowTurnRunning)
	seconds.Store(70)
	agent.release()
	saved := waitForWorkflowStatus(t, svc, row.ID, id, models.WorkflowTurnSucceeded)
	if saved.Result == nil || !saved.Result.StartedAt.Equal(live.UpdatedAt) {
		t.Fatal("live and persisted execution starts disagree")
	}
	if elapsed := saved.UpdatedAt.Sub(saved.Result.StartedAt); elapsed != 20*time.Second || elapsed >= time.Minute {
		t.Fatalf("50s of preparation and 20s of execution charged %v", elapsed)
	}
}

func TestWorkflowFailedPreparationPreservesPrivateRetry(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	base, _, _, db := newSoloFixture(t, port, 4)
	row := openReadyWorkflow(t, base, "private-preparation")
	var attempts atomic.Int64
	svc := NewSoloService(db, dispatchResident{base.sbx, func() error {
		if attempts.Add(1) == 1 {
			return errors.New("first wake failed")
		}
		return nil
	}}, base.agents, base.projects)
	agent := &dispatchChat{gateChat: newGateChat(false), images: make(chan []models.PromptImage, 2)}
	svc.SetChatterForTest(agent)
	in := workflowMessage(row, "Run this step")
	in.AllowCompletion = true
	in.Instruction = "synthetic-private-variable"
	in.InstructionImages = []models.PromptImage{{Ref: "blob:private-image", MimeType: "image/png"}}
	first := submitWorkflowTestTurn(t, svc, row.ID, in)
	failed := waitForWorkflowStatus(t, svc, row.ID, first, models.WorkflowTurnFailed)
	if failed.Result == nil || !failed.Result.NotDispatched || !failed.Result.StartedAt.IsZero() || agent.count() != 0 {
		t.Fatal("failed preparation was treated as dispatch")
	}
	in.RequestID = "retry"
	second := submitWorkflowTestTurn(t, svc, row.ID, in)
	waitForWorkflowStatus(t, svc, row.ID, second, models.WorkflowTurnSucceeded)
	if got := agent.snapshot(); len(got) != 1 || !strings.Contains(got[0], in.Instruction) {
		t.Fatal("Agent did not receive exactly one private instruction")
	}
	if images := <-agent.images; len(images) != 1 || images[0].Ref != "blob:private-image" {
		t.Fatal("missing variable image")
	}
	messages, err := svc.Transcript(row.ID, row.UserID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(messages)
	if err != nil || strings.Contains(string(data), in.Instruction) || strings.Contains(string(data), "private-image") {
		t.Fatal("private retry leaked into transcript")
	}
}

type dispatchChat struct {
	*gateChat
	images chan []models.PromptImage
}

func (c *dispatchChat) ChatWithTimeout(ctx context.Context, id uint, text string, images []models.PromptImage, timeout time.Duration, exec *models.ChatExecution, stream func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	c.images <- images
	return c.gateChat.ChatWithTimeout(ctx, id, text, images, timeout, exec, stream)
}
