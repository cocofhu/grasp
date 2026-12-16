package session

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/models"
	runmodule "github.com/cocofhu/grasp/internal/run"
)

type closeSessions struct {
	api.Sessions
	svc *SoloService
}

type closeSession struct {
	api.Session
	svc *SoloService
	id  string
}

func (s closeSessions) Get(_ context.Context, id string) (api.Session, error) {
	return closeSession{svc: s.svc, id: id}, nil
}

func (s closeSession) ID() string { return s.id }

func (s closeSession) Close(ctx context.Context) error { return s.svc.CloseWorkflow(ctx, s.id) }

func TestWorkflowStartupHonorsCancelledRunBeforeCleanup(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, old, "cancelled-at-boot")
	acceptWorkflowReceipt(t, old, row, "queued")
	flow := &models.RunSessionFlow{Owner: row.UserID, NodeID: "clarify", CloseQueued: true}
	// Cancellation committed just before an interruption prevented session cleanup.
	update := models.Run{
		SessionID: row.ID, ExecutionVersion: models.RunExecutionSession,
		Status: models.RunStatusCancelled, SessionFlow: flow,
	}
	if err := db.Model(&models.Run{}).Where("id = ?", *row.RunID).
		Select("session_id", "execution_version", "status", "session_flow").
		Updates(update).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewSoloService(db, old.sbx, old.agents, old.projects)
	agent := newGateChat(false)
	svc.SetChatterForTest(agent)
	arts := artifact.NewLegacyService(db)
	e := engine.New(db, mcp.NewHost(arts), arts, 1, modelconfig.NewSelection(db), nil, nil)
	e.SessionRecords = runmodule.NewSessionExecution(db)
	e.Sessions = closeSessions{svc: svc}
	// Limit the outage to the pending-close scan during startup.
	var outage atomic.Bool
	outage.Store(true)
	var failed atomic.Int32
	if err := db.Callback().Query().Before("gorm:query").Register("fail-pending-close-scan", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*[]models.Run); ok && slices.Contains(tx.Statement.Selects, "session_flow") && outage.Load() {
			failed.Add(1)
			_ = tx.AddError(errors.New("cleanup query temporarily unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	e.Start()
	defer e.Close()
	if failed.Load() == 0 {
		t.Fatal("failed to inject outage")
	}
	svc.RestoreQueuedTurns()
	var status models.WorkflowTurnStatus
	waitFor(t, "turn settled", func() bool {
		receipt, err := svc.workflowTurns.Find(t.Context(), row.ID, "queued")
		if err != nil || receipt == nil {
			return false
		}
		status = receipt.Status
		return status.Terminal()
	})
	if status != models.WorkflowTurnStopped || agent.count() != 0 || svc.lookup(row.ID) != nil {
		t.Fatalf("cancelled workflow recovered a worker, status=%s calls=%d", status, agent.count())
	}
	outage.Store(false)
	waitFor(t, "cleanup retries", func() bool {
		r, _, err := e.SessionRecords.Read(t.Context(), *row.RunID)
		return err == nil && !r.SessionFlow.CloseQueued
	})
}

func TestWorkflowRestoreDefersUnreadableRun(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 2)
	row := openReadyWorkflow(t, old, "transient-owner")
	acceptWorkflowReceipt(t, old, row, "pending")
	svc := NewSoloService(db, old.sbx, old.agents, old.projects)
	agent := newGateChat(false)
	svc.SetChatterForTest(agent)
	var outage atomic.Bool
	outage.Store(true)
	if err := db.Callback().Query().Before("gorm:query").Register("fail-workflow-owner", func(tx *gorm.DB) {
		if tx.Statement.Table == "runs" && outage.Load() {
			_ = tx.AddError(errors.New("owner temporarily unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	svc.RestoreQueuedTurns()
	if !svc.runtime.Deferred(row.ID) || svc.lookup(row.ID) != nil || agent.count() != 0 {
		t.Fatal("unreadable owner must keep its FIFO deferred")
	}
	outage.Store(false)
	waitForWorkflowStatus(t, svc, row.ID, "pending", models.WorkflowTurnSucceeded)
	if agent.count() != 1 {
		t.Fatalf("calls=%d", agent.count())
	}
}

func TestWorkflowRunEndsBetweenAdmissionAndDispatch(t *testing.T) {
	for _, stage := range []string{"before claim", "after claim"} {
		t.Run(stage, func(t *testing.T) {
			acp, port := fakeACPServer(t)
			defer acp.Close()
			base, _, _, db := newSoloFixture(t, port, 2)
			row := openReadyWorkflow(t, base, "run-ended")
			end := func() error {
				update := models.Run{Status: models.RunStatusCancelled}
				if stage == "before claim" {
					update = models.Run{Status: models.RunStatusRunning, SessionFlow: &models.RunSessionFlow{CloseQueued: true}}
				}
				return db.Model(&models.Run{ID: *row.RunID}).Select("session_flow", "status").Updates(update).Error
			}
			if stage == "before claim" {
				if err := end(); err != nil {
					t.Fatal(err)
				}
			}
			svc := NewSoloService(db, dispatchResident{base.sbx, func() error {
				if stage == "before claim" {
					t.Error("prepared an input for a closing run")
					return nil
				}
				return end()
			}}, base.agents, base.projects)
			agent := newGateChat(false)
			svc.SetChatterForTest(agent)
			id := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "pending"))
			waitFor(t, "worker exited", svc.findQueue(row.ID).Ready)
			got, err := svc.WorkflowTurn(t.Context(), row.ID, id)
			if err != nil || got == nil || got.Status != models.WorkflowTurnStopped || got.Result == nil || !got.Result.NotDispatched || agent.count() != 0 {
				t.Fatalf("receipt=%+v calls=%d err=%v", got, agent.count(), err)
			}
		})
	}
}

// Exercise the conditional receipt writes with each supported JSON dialect.
func TestWorkflowRunGuardsDispatch(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { checkWorkflowRunGuard(t, databasetest.TemporarySQLite(t)) })
	for _, tc := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{{config.DatabaseDriverMySQL, databasetest.MySQLDSN}, {config.DatabaseDriverPostgres, databasetest.PostgresDSN}} {
		t.Run(string(tc.driver), func(t *testing.T) {
			cfg := config.DatabaseConfig{Driver: tc.driver, DSN: tc.dsn(t)}
			db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			checkWorkflowRunGuard(t, db)
		})
	}
}

func checkWorkflowRunGuard(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := t.Context()
	run := models.Run{ID: "owner", SessionID: "session", Status: models.RunStatusQueued, ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "alice"}}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	store := chatsession.NewWorkflowTurns(db)
	turns := store.WithRunFilter(runmodule.DispatchableRuns)
	row := chatsession.WorkflowReceipt{ID: "input", RunID: run.ID, SessionID: run.SessionID, StateRunID: 1, NodeID: "clarify"}
	if ok, err := turns.Accept(ctx, row); err != nil || !ok {
		t.Fatalf("accept=%t err=%v", ok, err)
	}
	if ok, err := store.CanDispatch(ctx, run.SessionID, run.ID); ok || err == nil {
		t.Fatalf("unguarded lookup allowed=%t err=%v", ok, err)
	}
	if ok, err := store.Claim(ctx, run.SessionID, row.Scope()); ok || err == nil {
		t.Fatalf("unguarded claim=%t err=%v", ok, err)
	}
	if ok, err := turns.CanDispatch(ctx, "other", run.ID); ok || err != nil {
		t.Fatalf("unbound session allowed=%t err=%v", ok, err)
	}
	if ok, err := turns.Claim(ctx, run.SessionID, row.Scope()); !ok || err != nil {
		t.Fatalf("requeued run claim=%t err=%v", ok, err)
	}
	run.SessionFlow.CloseQueued = true
	if err := db.Model(&run).Select("session_flow").Updates(&run).Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := turns.Start(ctx, run.SessionID, row.ID); ok || err != nil {
		t.Fatalf("closing run dispatch=%t err=%v", ok, err)
	}
	run.Status, run.SessionFlow = models.RunStatusFailed, nil
	if err := db.Model(&run).Select("status", "session_flow").Updates(&run).Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := turns.Start(ctx, run.SessionID, row.ID); ok || err != nil {
		t.Fatalf("failed run dispatch=%t err=%v", ok, err)
	}
}
