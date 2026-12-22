package turnqueue

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

func executionHead(claim string) []PendingTurn {
	return []PendingTurn{{ID: "turn", Started: true, Payload: []byte(fmt.Sprintf(`{"ID":"turn","Claim":%q}`, claim))}}
}

func TestExecutionFencing(t *testing.T) {
	testQueueStores(t, func(t *testing.T, db *gorm.DB) {
		const key = "session"
		a, b := NewPendingStore(db).Fenced(), NewPendingStore(db).Fenced()
		initial, replacement := executionHead("alpha"), executionHead("bravo")
		if err := a.Save(key, initial); err != nil {
			t.Fatal(err)
		}
		epoch := func(claim string, want int64) {
			t.Helper()
			got, err := a.ActiveEpoch(t.Context(), key, "turn", claim)
			if got != want || want == 0 && !errors.Is(err, ErrQueueReplaced) || want > 0 && err != nil {
				t.Fatalf("epoch %q: got %d %v want %d", claim, got, err, want)
			}
		}
		epoch("alpha", 1)
		if _, err := a.ActiveEpoch(t.Context(), key, "other", "alpha"); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("other turn: %v", err)
		}
		b.Expect(initial)
		if err := b.Save(key, replacement); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("live takeover: %v", err)
		}
		if err := execution(db, key).UpdateColumn("expires_at", gorm.Expr("expires_at - 1000")).Error; err != nil {
			t.Fatal(err)
		}
		if err := a.renew(t.Context(), key, "alpha", 1); err != nil {
			t.Fatal(err)
		}
		if err := execution(db, key).UpdateColumn("expires_at", 0).Error; err != nil {
			t.Fatal(err)
		}
		if err := a.renew(t.Context(), key, "alpha", 1); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("revived: %v", err)
		}
		epoch("alpha", 0)
		if err := a.Save(key, initial); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("expired checkpoint: %v", err)
		}
		if err := a.Save(key, nil); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("expired completion: %v", err)
		}
		if ok, err := OwnsTurn(db, key, "turn", "alpha"); err != nil || ok {
			t.Fatalf("expired transcript: %v %v", ok, err)
		}
		if err := db.Transaction(func(tx *gorm.DB) error { return GuardInterrupted(tx, key, "turn", "alpha") }); err != nil {
			t.Fatal(err)
		}
		if err := b.Save(key, replacement); err != nil {
			t.Fatal(err)
		}
		epoch("alpha", 0)
		epoch("bravo", 2)
		if err := a.Relinquish(t.Context(), key, "alpha"); err != nil {
			t.Fatal(err)
		}
		if err := a.Save(key, nil); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("late completion: %v", err)
		}
		if err := GuardInterrupted(db, key, "turn", "alpha"); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("late settlement: %v", err)
		}
		if err := GuardInterrupted(db, key, "turn", "bravo"); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("live settlement: %v", err)
		}
		if ok, err := OwnsTurn(db, key, "turn", "bravo"); err != nil || !ok {
			t.Fatalf("successor: %v %v", ok, err)
		}
		if err := b.Save(key, nil); err != nil {
			t.Fatal(err)
		}
		if err := a.Save(key, initial); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("replay: %v", err)
		}
		c := NewPendingStore(db).Fenced()
		if err := c.Save(key, executionHead("charlie")); err != nil {
			t.Fatal(err)
		}
		if c.currentEpoch(key, "charlie") != 3 {
			t.Fatal("epoch reused after idle")
		}
	})
}

func TestTakeoverRollsBackWithQueue(t *testing.T) {
	testQueueStores(t, func(t *testing.T, db *gorm.DB) {
		const key = "session"
		a, b := NewPendingStore(db).Fenced(), NewPendingStore(db).Fenced()
		original := executionHead("alpha")
		if err := a.Save(key, original); err != nil {
			t.Fatal(err)
		}
		if err := a.Relinquish(t.Context(), key, "alpha"); err != nil {
			t.Fatal(err)
		}
		b.Expect(original)
		rejected := errors.New("write rejected")
		b.onDiscard = func(context.Context, string, []string) error { return rejected }
		if err := b.Clear(key, func(bool, []byte) (bool, error) { return true, nil }); !errors.Is(err, rejected) {
			t.Fatalf("rollback: %v", err)
		}
		var lease turnqueueschema.ChatExecution
		if err := execution(db, key).Take(&lease).Error; err != nil || lease.Claim == nil || *lease.Claim != "alpha" || lease.Epoch != 1 || !a.matches(key, original) {
			t.Fatalf("partial commit: %v %v", lease, err)
		}
	})
}
