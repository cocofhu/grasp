package turnqueue

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

func TestTenantExecutionCapacity(t *testing.T) {
	testQueueStores(t, checkCapacity)
}

func checkCapacity(t *testing.T, db *gorm.DB) {
	t.Helper()
	const parallel, slots = 12, 2
	// A previous release persisted a different policy. Keep the lock row
	// untouched and enforce each controller's configured limit.
	const previous = 91
	if err := db.Create(&turnqueueschema.ChatCapacity{MaxConcurrentTurns: previous}).Error; err != nil {
		t.Fatal(err)
	}
	var writers [parallel]*PendingStore
	var heads [parallel][]PendingTurn
	var keys [parallel]string
	for i := range parallel {
		base, err := OpenPendingStore(db, func() int { return slots })
		if err != nil {
			t.Fatal(err)
		}
		writers[i] = base.WithWakeups(nil).WithDiscard(nil).Fenced()
		keys[i] = fmt.Sprintf("session-%d", i)
		heads[i] = executionHead(fmt.Sprintf("claim-%d", i))
		heads[i][0].ID = fmt.Sprintf("turn-%d", i)
		first := heads[i][0]
		first.Started = false
		if err := writers[i].Save(keys[i], []PendingTurn{first}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := OpenPendingStore(db, func() int { return 0 }); err != nil {
		t.Fatalf("second controller rejected during reload: %v", err)
	}
	var lock turnqueueschema.ChatCapacity
	if err := db.Take(&lock).Error; err != nil || lock.MaxConcurrentTurns != previous {
		t.Fatalf("controller modified the existing lock row: %+v, %v", lock, err)
	}
	gate := make(chan struct{})
	type result struct {
		index int
		err   error
	}
	done := make(chan result, parallel)
	activate := func(i int) error { return writers[i].Save(keys[i], heads[i]) }
	for i := range parallel {
		go func() { <-gate; done <- result{i, activate(i)} }()
	}
	close(gate)
	var winners, waiters []int
	for range parallel {
		r := <-done
		switch {
		case r.err == nil:
			winners = append(winners, r.index)
		case errors.Is(r.err, errTurnCapacity):
			waiters = append(waiters, r.index)
		default:
			t.Errorf("activation %d: %v", r.index, r.err)
		}
	}
	if len(winners) != slots || len(waiters) != parallel-slots {
		t.Fatalf("winners %v, waiters %v", winners, waiters)
	}
	for _, i := range waiters {
		turns, err := writers[i].ReadQueue(t.Context(), keys[i], false)
		if err != nil || len(turns) != 1 || turns[0].Started {
			t.Fatalf("lost waiter %d: %v", i, err)
		}
	}
	peer, err := OpenPendingStore(db, func() int { return slots })
	if err != nil {
		t.Fatal(err)
	}
	if err := peer.Save("bypass", executionHead("bypass")); !errors.Is(err, errTurnCapacity) {
		t.Fatalf("bypassed tenant limit %v", err)
	}
	if err := activate(winners[0]); err != nil {
		t.Fatal("checkpoint consumed a second slot", err)
	}
	if err := writers[winners[0]].Save(keys[winners[0]], nil); err != nil {
		t.Fatal(err)
	}
	if err := activate(waiters[0]); err != nil {
		t.Fatal("completion leaked a slot", err)
	}
	if err := execution(db, keys[winners[1]]).UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := activate(waiters[1]); err != nil {
		t.Fatal("dead process leaked a slot", err)
	}
	if err := activate(winners[1]); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("expired worker returned %v", err)
	}
	if err := activate(waiters[2]); !errors.Is(err, errTurnCapacity) {
		t.Fatalf("overcommit %v", err)
	}
}

func TestOccupiedSlotKeepsCancellableWaiter(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	base, err := OpenPendingStore(db, func() int { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	owner := base.Fenced()
	if err := owner.Save("owner", executionHead("one")); err != nil {
		t.Fatal(err)
	}
	waiting := base.Fenced()
	notify := make(chan error, 4)
	persist := Persister(waiting, "waiting", func(turn *editTurn) string { return turn.ID })
	ran := make(chan string, 2)
	queue := New(Config[*editTurn]{
		View: func(turn *editTurn) ItemView { return ItemView{ID: turn.ID} },
		Persist: func(active *editTurn, started bool, items []*editTurn) error {
			err := persist(active, started, items)
			if started {
				select {
				case notify <- err:
				default:
				}
			}
			return err
		},
		Execute: func(_ context.Context, turn *editTurn) (bool, error) { ran <- turn.ID; return false, nil },
		Publish: func(string, map[string]any) {},
	})
	for _, id := range []string{"cancel", "proceed"} {
		if _, err := queue.Enqueue(&editTurn{ID: id, Claim: id}, nil); err != nil {
			t.Fatal(err)
		}
		waitFor(t, func() bool { return len(notify) > 0 })
		if err := <-notify; !errors.Is(err, errTurnCapacity) {
			t.Fatalf("wanted backpressure, got %v", err)
		}
		if id == "cancel" {
			queue.Cancel(true)
			waitFor(t, queue.Idle)
		} else if err := owner.Save("owner", nil); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, queue.Idle)
	if len(ran) != 1 || <-ran != "proceed" {
		t.Fatal("unexpected dispatch")
	}
}

func TestUnlimitedCapacityAllowsIndependentWriters(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	booted, err := OpenPendingStore(db, func() int { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	for i, store := range []*PendingStore{booted, NewPendingStore(db)} {
		key := fmt.Sprintf("turn-%d", i)
		head := executionHead(key)
		head[0].ID = key
		if err := store.Fenced().Save(key, head); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCapacityLockStorageErrors(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := OpenPendingStore(db.WithContext(ctx), func() int { return 1 }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled bootstrap: %v", err)
	}

	store, err := OpenPendingStore(db, func() int { return 5 })
	if err != nil {
		t.Fatal(err)
	}
	var row turnqueueschema.ChatCapacity
	if err := db.Take(&row).Error; err != nil || row.MaxConcurrentTurns != 0 {
		t.Fatalf("configured limit reached storage: %+v %v", row, err)
	}
	if err := db.Where("tenant_id = ?", row.TenantID).Delete(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Fenced().Save("one", executionHead("one")); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing lock should fail activation: %v", err)
	}
}

func TestCapacityReadFailureRollsBackActivation(t *testing.T) {
	for _, table := range []string{"chat_capacities", "chat_executions"} {
		t.Run(table, func(t *testing.T) {
			db := databasetest.TemporarySQLite(t)
			store, err := OpenPendingStore(db, func() int { return 1 })
			if err != nil {
				t.Fatal(err)
			}
			writer := store.Fenced()
			failure := errors.New("lost database while reserving capacity")
			const hook = "test:capacity_reservation"
			if err := db.Callback().Query().Before("gorm:query").Register(hook, func(tx *gorm.DB) {
				_, count := tx.Statement.Dest.(*int64)
				if tx.Statement.Table == table && (table == "chat_capacities" || count) {
					_ = tx.AddError(failure)
				}
			}); err != nil {
				t.Fatal(err)
			}
			err = writer.Save("one", executionHead("one"))
			if removeErr := db.Callback().Query().Remove(hook); removeErr != nil {
				t.Fatal(removeErr)
			}
			if !errors.Is(err, failure) {
				t.Fatalf("activation ignored the database failure: %v", err)
			}
			pending, _, err := store.Load()
			if err != nil || len(pending) != 0 {
				t.Fatalf("partial activation survived: %v, %v", pending, err)
			}
			if err := writer.Save("two", executionHead("two")); err != nil {
				t.Fatalf("failed activation consumed a slot: %v", err)
			}
		})
	}
}
