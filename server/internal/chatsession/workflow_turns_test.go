package chatsession

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	runmodule "github.com/cocofhu/grasp/internal/run"
)

func TestWorkflowTurnReceiptsPreserveQueueOrderAndFirstResult(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	accept := func(id string) bool {
		t.Helper()
		return acceptWorkflowTurn(t, store, id, 1)
	}
	start := func(id string) {
		t.Helper()
		started, err := store.Start(ctx, "session", id)
		if err != nil || !started {
			t.Fatalf("start %q: %t %v", id, started, err)
		}
	}
	finish := func(id string, status models.WorkflowTurnStatus) {
		t.Helper()
		if err := store.Settle(ctx, "session", id, status, models.WorkflowTurnResult{Text: string(status)}); err != nil {
			t.Fatal(err)
		}
	}

	for _, id := range []string{"first", "second", "third", "fourth"} {
		if !accept(id) {
			t.Fatalf("unexpected duplicate %q", id)
		}
	}
	start("first")
	finish("first", models.WorkflowTurnStopped)
	finish("first", models.WorkflowTurnSucceeded)
	start("second")
	finish("second", models.WorkflowTurnSucceeded)
	if accept("first") || !accept("latest") {
		t.Fatal("receipt did not distinguish duplicate and new inputs")
	}
	pending, err := store.Unfinished(ctx)
	if err != nil || len(pending) != 3 || pending[0].ID != "third" || pending[1].ID != "fourth" || pending[2].ID != "latest" {
		t.Fatalf("queue after completed inputs: %+v %v", pending, err)
	}
	if err := store.Reorder(ctx, "session", []string{"latest", "fourth", "third"}); err != nil {
		t.Fatal(err)
	}
	pending, err = store.Unfinished(ctx)
	if err != nil || len(pending) != 3 || pending[0].ID != "latest" || pending[2].ID != "third" {
		t.Fatalf("recovered order: %+v %v", pending, err)
	}
	other, err := store.UnfinishedSession(ctx, "another-session")
	if err != nil || len(other) != 0 {
		t.Fatalf("session cleanup saw unrelated receipts: %+v %v", other, err)
	}
	own, err := store.UnfinishedSession(ctx, "session")
	if err != nil || len(own) != 3 || own[0].ID != "latest" {
		t.Fatalf("session cleanup lost unfinished receipts: %+v %v", own, err)
	}
	row, err := store.Find(ctx, "session", "first")
	if err != nil || row == nil || row.Status != models.WorkflowTurnStopped || row.Result == nil || row.Result.Text != string(models.WorkflowTurnStopped) {
		t.Fatalf("late completion overwrote the result: %+v %v", row, err)
	}
}

func openWorkflowTurnTestStore(t *testing.T) *WorkflowTurns {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "turns.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	run := models.Run{ID: "run", SessionID: "session", ExecutionVersion: models.RunExecutionSession, Status: models.RunStatusRunning, SessionFlow: &models.RunSessionFlow{Owner: "alice"}}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	return NewWorkflowTurns(db).WithRunFilter(runmodule.DispatchableRuns)
}

func acceptWorkflowTurn(t *testing.T, store *WorkflowTurns, id string, visit uint) bool {
	t.Helper()
	added, err := store.Accept(t.Context(), WorkflowReceipt{
		ID: id, SessionID: "session", RunID: "run", StateRunID: visit, NodeID: "clarify", Payload: []byte(id),
	})
	if err != nil {
		t.Fatal(err)
	}
	return added
}

func TestWorkflowTranscriptScopesSurviveSettlement(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	acceptWorkflowTurn(t, store, "a", 1)
	if ok, err := store.Start(ctx, "session", "a"); !ok || err != nil {
		t.Fatalf("start: %v %v", ok, err)
	}
	if err := store.Settle(ctx, "session", "a", models.WorkflowTurnSucceeded, models.WorkflowTurnResult{Text: "private"}); err != nil {
		t.Fatal(err)
	}
	acceptWorkflowTurn(t, store, "b", 2)
	for _, pair := range [][2]string{{"run", "other"}, {"other", "session"}} {
		if rows, err := store.Transcript(ctx, pair[0], pair[1]); err != nil || len(rows) != 0 {
			t.Fatalf("unexpected rows: %v %v", rows, err)
		}
	}
	rows, err := store.Transcript(ctx, "run", "session")
	if err != nil || len(rows) != 2 || rows[0].TurnID != "a" || rows[1].TurnID != "b" || rows[0].StateRunID != 1 || rows[1].StateRunID != 2 || rows[0].RunID != "run" || rows[0].NodeID != "clarify" {
		t.Fatalf("scopes: %v %v", rows, err)
	}
}

func TestWorkflowTurnKeepsActiveScopeWhileSteering(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	acceptWorkflowTurn(t, store, "active", 1)
	acceptWorkflowTurn(t, store, "steer", 1)
	if _, found, err := store.ActiveScope(ctx, "run"); err != nil || found {
		t.Fatalf("queued input received write authority: %t %v", found, err)
	}
	if started, err := store.Start(ctx, "session", "active"); err != nil || !started {
		t.Fatalf("start: %t %v", started, err)
	}
	if started, err := store.Start(ctx, "session", "steer"); err == nil || started {
		t.Fatalf("a second worker acquired the session: %t %v", started, err)
	}
	if started, err := store.BeginSteer(ctx, "session", "steer", "attempt"); err != nil || !started {
		t.Fatalf("begin steer: %t %v", started, err)
	}
	scope, found, err := store.ActiveScope(ctx, "run")
	if err != nil || !found || scope.TurnID != "active" || scope.StateRunID != 1 {
		t.Fatalf("steer displaced the writer scope: %+v %t %v", scope, found, err)
	}
	if err := store.ReleaseSteer(ctx, "session", "steer", "attempt"); err != nil {
		t.Fatal(err)
	}
	row, err := store.Find(ctx, "session", "steer")
	if err != nil || row == nil || row.Status != models.WorkflowTurnQueued || string(row.Payload) != "steer" {
		t.Fatalf("declined steer lost its queued payload: %+v %v", row, err)
	}
}

func TestWorkflowTurnOnlyChargesTheWorker(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	for _, id := range []string{"worker", "joined", "dropped"} {
		acceptWorkflowTurn(t, store, id, 1)
	}
	lookup := func(id string) *WorkflowReceipt {
		t.Helper()
		row, err := store.Find(ctx, "session", id)
		if err != nil || row == nil {
			t.Fatalf("read %q: %v", id, err)
		}
		return row
	}
	if ok, err := store.Start(ctx, "session", "worker"); !ok || err != nil {
		t.Fatalf("claim: %t %v", ok, err)
	}
	claim := lookup("worker").UpdatedAt
	if ok, err := store.BeginSteer(ctx, "session", "joined", "attempt"); !ok || err != nil {
		t.Fatalf("steer: %t %v", ok, err)
	}
	for id, status := range map[string]models.WorkflowTurnStatus{
		"worker": models.WorkflowTurnSucceeded, "joined": models.WorkflowTurnJoined, "dropped": models.WorkflowTurnStopped,
	} {
		if err := store.Settle(ctx, "session", id, status, models.WorkflowTurnResult{}); err != nil {
			t.Fatal(err)
		}
	}
	if claim.IsZero() || !lookup("worker").Result.StartedAt.Equal(claim) ||
		!lookup("joined").Result.StartedAt.IsZero() || !lookup("dropped").Result.StartedAt.IsZero() {
		t.Fatal("settling changed which delivery owned the worker")
	}
}

func TestWorkflowTurnAbandonmentRespectsReservation(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	acceptWorkflowTurn(t, store, "first", 1)
	acceptWorkflowTurn(t, store, "next", 1)
	scope := models.WorkflowTurnScope{RunID: "run", NodeID: "clarify", StateRunID: 1, TurnID: "first"}
	if claimed, err := store.Claim(ctx, "session", scope); err != nil || !claimed {
		t.Fatalf("claim: %v %v", claimed, err)
	}
	stale := scope
	stale.StateRunID++
	if err := store.FailUndispatched(ctx, "session", stale, "wrong visit", models.WorkflowTurnPreparing); err != nil {
		t.Fatal(err)
	}
	if err := store.FailUndispatched(ctx, "session", scope, "another worker", models.WorkflowTurnQueued); err != nil {
		t.Fatal(err)
	}
	row, err := store.Find(ctx, "session", "first")
	if err != nil || row == nil || row.Status != models.WorkflowTurnPreparing {
		t.Fatalf("reservation lost: %+v %v", row, err)
	}
	if err := store.RequestStop(ctx, "session", "first"); err != nil {
		t.Fatal(err)
	}
	if err := store.FailUndispatched(ctx, "session", scope, "unavailable", models.WorkflowTurnQueued, models.WorkflowTurnPreparing); err != nil {
		t.Fatal(err)
	}
	if err := store.Settle(ctx, "session", "first", models.WorkflowTurnSucceeded, models.WorkflowTurnResult{}); err != nil {
		t.Fatal(err)
	}
	row, err = store.Find(ctx, "session", "first")
	if err != nil || row == nil || row.Status != models.WorkflowTurnFailed || row.Result == nil || !row.Result.UserStopped || !row.Result.NotDispatched || len(row.Payload) != 0 {
		t.Fatalf("stop or failed reservation lost: %+v %v", row, err)
	}
	if started, err := store.Start(ctx, "session", "next"); err != nil || !started {
		t.Fatalf("worker not released: %v %v", started, err)
	}
}

func TestWorkflowStopBeforeSettlementCommit(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	acceptWorkflowTurn(t, store, "active", 1)
	if ok, err := store.Start(ctx, "session", "active"); !ok || err != nil {
		t.Fatal(err)
	}
	paused, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var first atomic.Bool
	if err := store.db.For(ctx).Callback().Update().Before("gorm:begin_transaction").Register("pause-terminal-write", func(tx *gorm.DB) {
		update, ok := tx.Statement.Dest.(models.WorkflowTurn)
		if ok && update.Status == models.WorkflowTurnFailed && first.CompareAndSwap(false, true) {
			close(paused)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- store.Settle(ctx, "session", "active", models.WorkflowTurnFailed, models.WorkflowTurnResult{Error: "interrupted"})
	}()
	select {
	case <-paused:
	case <-time.After(4 * time.Second):
		t.Fatal("settlement never reached update")
	}
	if err := store.RequestStop(ctx, "session", "active"); err != nil {
		t.Fatal(err)
	}
	before, err := store.Find(ctx, "session", "active")
	if err != nil || before.Result == nil || !before.Result.UserStopped {
		t.Fatalf("stop was not persisted: %+v, %v", before, err)
	}
	unblock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	after, err := store.Find(ctx, "session", "active")
	if err != nil || after.Status != models.WorkflowTurnFailed || after.Result == nil || !after.Result.UserStopped || after.Result.Error != "interrupted" || !after.Result.StartedAt.Equal(before.UpdatedAt) {
		t.Fatalf("lost concurrent stop: %+v, %v", after, err)
	}
}

func TestWorkflowTurnDropsOnlyQueuedRequests(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	acceptWorkflowTurn(t, store, "active", 1)
	acceptWorkflowTurn(t, store, "removed", 2)
	acceptWorkflowTurn(t, store, "waiting", 2)
	if busy, err := store.HasOtherVisit(ctx, "session", 1); err != nil || !busy {
		t.Fatalf("queue lost visit ownership: %t %v", busy, err)
	}
	if started, err := store.Start(ctx, "session", "active"); err != nil || !started {
		t.Fatalf("start: %t %v", started, err)
	}
	if err := store.DropPending(ctx, "session", []string{"active", "removed"}); err != nil {
		t.Fatal(err)
	}
	if err := store.DropQueuedSession(ctx, "session"); err != nil {
		t.Fatal(err)
	}
	if row, err := store.Find(ctx, "another-session", "removed"); err != nil || row != nil {
		t.Fatalf("another session could read the receipt: %+v %v", row, err)
	}
	if busy, err := store.HasOtherVisit(ctx, "session", 1); err != nil || busy {
		t.Fatalf("a discarded visit blocks handoff: %t %v", busy, err)
	}
	if busy, err := store.HasUnfinished(ctx, "session"); err != nil || !busy {
		t.Fatalf("dropping queued receipts interrupted the active request: %t %v", busy, err)
	}
	for _, id := range []string{"removed", "waiting"} {
		row, err := store.Find(ctx, "session", id)
		if err != nil || row == nil || row.Status != models.WorkflowTurnStopped || len(row.Payload) != 0 {
			t.Fatalf("discarded request lost its receipt or kept its payload: %+v %v", row, err)
		}
		if row.Result == nil || !row.Result.NotDispatched || row.Result.UserStopped {
			t.Errorf("%s lost proof of non-delivery: %+v", id, row.Result)
		}
	}
}

func TestWorkflowSupplementAdmissionUsesCurrentTransaction(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	acceptWorkflowTurn(t, store, "active", 1)
	target := models.WorkflowTurnScope{RunID: "run", StateRunID: 1, NodeID: "clarify", TurnID: "active"}
	check := func(ctx context.Context, target models.WorkflowTurnScope, want bool) {
		t.Helper()
		got, err := store.CanSupplement(ctx, "session", target)
		if err != nil || got != want {
			t.Fatalf("target %+v accepting=%v, want %v: %v", target, got, want, err)
		}
	}
	check(ctx, target, true)
	stale := target
	stale.StateRunID++
	check(ctx, stale, false)
	if started, err := store.Start(ctx, "session", "active"); err != nil || !started {
		t.Fatalf("start: %v %v", started, err)
	}
	check(ctx, target, true)
	tx := store.db.For(ctx).Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	stopping := database.WithTx(ctx, tx)
	if err := store.RequestStop(stopping, "session", "active"); err != nil {
		t.Fatal(err)
	}
	check(stopping, target, false)
	if err := tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	tx = nil
	check(ctx, target, true)
	if err := store.Settle(ctx, "session", "active", models.WorkflowTurnSucceeded, models.WorkflowTurnResult{}); err != nil {
		t.Fatal(err)
	}
	check(ctx, target, false)
}

func TestWorkflowSteerReleaseRequiresOwnClaim(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	acceptWorkflowTurn(t, store, "extra", 1)
	begin := func(claim string) {
		t.Helper()
		if ok, err := store.BeginSteer(ctx, "session", "extra", claim); err != nil || !ok {
			t.Fatalf("claim %s: %v %v", claim, ok, err)
		}
	}
	release := func(claim string) {
		t.Helper()
		if err := store.ReleaseSteer(ctx, "session", "extra", claim); err != nil {
			t.Fatal(err)
		}
	}
	begin("first")
	release("first")
	begin("second")
	release("first")
	row, err := store.Find(ctx, "session", "extra")
	if err != nil || row == nil || row.Status != models.WorkflowTurnSteering || row.Result == nil || row.Result.SteerClaim != "second" {
		t.Fatalf("stale release claimed the newer attempt: %+v %v", row, err)
	}
	if err := store.RememberJoin(ctx, "session", "extra", "active"); err != nil {
		t.Fatal(err)
	}
	release("second")
	row, err = store.Find(ctx, "session", "extra")
	if err != nil || row == nil || row.Status != models.WorkflowTurnSteering || row.Result == nil || row.Result.JoinedTurnID != "active" {
		t.Fatalf("positive delivery evidence was lost: %+v %v", row, err)
	}
}
