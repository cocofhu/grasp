package chatsession

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
)

func TestWithdrawPendingGuardsDelivery(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	for _, id := range []string{"running", "joined", "declined"} {
		acceptWorkflowTurn(t, store, id, 1)
	}
	if err := store.WithdrawPending(ctx, "session", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing item: %v", err)
	}
	if err := store.WithdrawPending(ctx, "other", "running"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-session withdrawal: %v", err)
	}
	if started, err := store.Start(ctx, "session", "running"); err != nil || !started {
		t.Fatalf("start: %v, %v", started, err)
	}
	for _, id := range []string{"joined", "declined"} {
		if ok, err := store.BeginSteer(ctx, "session", id, "claim"); err != nil || !ok {
			t.Fatalf("begin steer: %v, %v", ok, err)
		}
	}
	if err := store.RememberJoin(ctx, "session", "joined", "running"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"running", "joined"} {
		if err := store.WithdrawPending(ctx, "session", id); !errors.Is(err, ErrRemoveActive) {
			t.Fatalf("withdrew %s: %v", id, err)
		}
	}
	if err := store.WithdrawPending(ctx, "session", "declined"); err != nil {
		t.Fatal(err)
	}
	if err := store.ReleaseSteer(ctx, "session", "declined", "claim"); err != nil {
		t.Fatal(err)
	}
	row, err := store.Find(ctx, "session", "declined")
	if err != nil || row == nil || row.Status != models.WorkflowTurnStopped || row.Result == nil || !row.Result.UserStopped || !row.Result.NotDispatched || row.Result.SteerClaim != "claim" {
		t.Fatalf("steer release undid withdrawal or lost receipt: %+v %v", row, err)
	}
}

func TestWithdrawPendingHandlesWriteFailure(t *testing.T) {
	for _, tc := range []struct {
		name      string
		committed bool
	}{
		{"before commit", false}, {"lost commit response", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openWorkflowTurnTestStore(t)
			ctx := t.Context()
			acceptWorkflowTurn(t, store, "confirm", 1)
			callbacks := store.db.For(ctx).Callback().Update()
			point := callbacks.Before("gorm:update")
			if tc.committed {
				point = callbacks.After("gorm:commit_or_rollback_transaction")
			}
			writeErr := errors.New("connection lost")
			var injected bool
			if err := point.Register("test:withdraw", func(tx *gorm.DB) {
				injected = true
				_ = tx.AddError(writeErr)
			}); err != nil {
				t.Fatal(err)
			}
			err := store.WithdrawPending(ctx, "session", "confirm")
			if !injected || tc.committed && err != nil || !tc.committed && !errors.Is(err, writeErr) {
				t.Fatalf("unexpected withdrawal result: %v", err)
			}
			row, err := store.Find(ctx, "session", "confirm")
			if err != nil || row == nil {
				t.Fatalf("missing receipt: %v", err)
			}
			if tc.committed {
				if row.Status != models.WorkflowTurnStopped || row.Result == nil || !row.Result.UserStopped || !row.Result.NotDispatched || len(row.Payload) != 0 {
					t.Fatalf("partial withdrawal: %+v", row)
				}
			} else if row.Status != models.WorkflowTurnQueued || row.Result != nil || len(row.Payload) == 0 {
				t.Fatalf("mutated after failed write: %+v", row)
			}
		})
	}
}

func TestWorkflowCleanupPreservesStopAndUncertainDelivery(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	for _, id := range []string{"stopped", "uncertain", "joined"} {
		acceptWorkflowTurn(t, store, id, 1)
	}
	if err := store.RequestStop(ctx, "session", "stopped"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"uncertain", "joined"} {
		if ok, err := store.BeginSteer(ctx, "session", id, "claim"); err != nil || !ok {
			t.Fatalf("steer %s: %v %v", id, ok, err)
		}
	}
	if err := store.RememberJoin(ctx, "session", "joined", "active"); err != nil {
		t.Fatal(err)
	}
	if err := store.DropQueuedSession(ctx, "session"); err != nil {
		t.Fatal(err)
	}
	row, err := store.Find(ctx, "session", "stopped")
	if err != nil || row == nil || row.Status != models.WorkflowTurnStopped || row.Result == nil || !row.Result.UserStopped || !row.Result.NotDispatched {
		t.Fatalf("cleanup lost a user stop: %+v %v", row, err)
	}
	for _, id := range []string{"uncertain", "joined"} {
		row, err := store.Find(ctx, "session", id)
		if err != nil || row == nil || row.Status != models.WorkflowTurnSteering || row.Result == nil || row.Result.NotDispatched {
			t.Fatalf("cleanup authorized replay of %s: %+v %v", id, row, err)
		}
	}
}

func TestWorkflowCleanupRollsBackPartialWrite(t *testing.T) {
	store := openWorkflowTurnTestStore(t)
	ctx := t.Context()
	ids := []string{"a", "b"}
	for _, id := range ids {
		acceptWorkflowTurn(t, store, id, 1)
	}
	writeErr := errors.New("second receipt write failed")
	writes := 0
	if err := store.db.For(ctx).Callback().Update().Before("gorm:update").Register("test:cleanup", func(tx *gorm.DB) {
		writes++
		if writes == 2 {
			_ = tx.AddError(writeErr)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.DropPending(ctx, "session", ids); !errors.Is(err, writeErr) {
		t.Fatalf("drop: %v", err)
	}
	for _, id := range ids {
		row, err := store.Find(ctx, "session", id)
		if err != nil || row == nil || row.Status != models.WorkflowTurnQueued || row.Result != nil || len(row.Payload) == 0 {
			t.Fatalf("partial cleanup of %s: %+v %v", id, row, err)
		}
	}
}
