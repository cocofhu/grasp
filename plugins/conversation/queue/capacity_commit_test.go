package turnqueue

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestCapacityDuringCommit(t *testing.T) {
	testServerStores(t, checkCapacityDuringCommit)
}

func checkCapacityDuringCommit(t *testing.T, db *gorm.DB) {
	t.Helper()
	store, err := OpenPendingStore(db, func() int { return 1 })
	if err != nil {
		t.Fatal(err)
	}
	// The holder is still unlimited while its peer has reloaded a limit of
	// one. Its renewal must still serialize with the peer's activation.
	holder, err := OpenPendingStore(db, func() int { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	a, b := holder.Fenced(), store.Fenced()
	head := executionHead("alpha")
	other := executionHead("bravo")
	other[0].ID = "other"
	other[0].Payload = []byte(`{"ID":"other","Claim":"bravo"}`)
	if err := a.Save("a", head); err != nil {
		t.Fatal(err)
	}
	if err := b.Save("b", other); !errors.Is(err, errTurnCapacity) {
		t.Fatalf("initial guard=%v", err)
	}
	epoch, err := store.ActiveEpoch(t.Context(), "a", "turn", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	// Reproduce the last second of the old lease using database time.
	if err := execution(db, "a").UpdateColumn("expires_at", gorm.Expr(clockMillis(db)+" + ?", 900)).Error; err != nil {
		t.Fatal(err)
	}
	updated, resume := make(chan struct{}), make(chan struct{})
	var armed atomic.Bool
	if err := db.Callback().Update().After("gorm:update").Register("test:pauseRenewal", func(tx *gorm.DB) {
		if tx.RowsAffected == 1 && tx.Error == nil && armed.CompareAndSwap(false, true) {
			close(updated)
			select {
			case <-resume:
			case <-time.After(4 * time.Second):
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- a.heartbeat(t.Context(), "a", "alpha", epoch) }()
	select {
	case <-updated:
	case e := <-done:
		t.Fatal("early return", e)
	case <-time.After(3 * time.Second):
		t.Fatal("no renewal")
	}
	waitForOldLeaseExpiry(t, store, resume)
	attempt := make(chan error, 1)
	go func() { attempt <- b.Save("b", other) }()
	var admitErr error
	select {
	case admitErr = <-attempt:
		close(resume)
	case <-time.After(500 * time.Millisecond):
		close(resume)
		admitErr = <-attempt
	}
	renewErr := <-done
	ea, x := store.ActiveEpoch(t.Context(), "a", "turn", "alpha")
	eb, y := store.ActiveEpoch(t.Context(), "b", "other", "bravo")
	if renewErr != nil || !errors.Is(admitErr, errTurnCapacity) || x != nil || ea != epoch || !errors.Is(y, ErrQueueReplaced) {
		t.Fatalf("limit=1 renewed=%v admitted=%v epochA=%d errA=%v epochB=%d errB=%v", renewErr, admitErr, ea, x, eb, y)
	}
}

func waitForOldLeaseExpiry(t *testing.T, store *PendingStore, resume chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, err := store.ActiveEpoch(t.Context(), "a", "turn", "alpha")
		if errors.Is(err, ErrQueueReplaced) {
			break
		}
		if err != nil {
			close(resume)
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			close(resume)
			t.Fatal("old lease did not expire")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
