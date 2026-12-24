package turnqueue

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
)

// Count actual SQL mutations, including redundant assignments of an unchanged
// reference. Each payload insert or update invokes the external serializer.
func TestPendingWritesOnlyChangedRows(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db).Fenced()
	persist := Persister(store, "session", func(item *storedItem) string { return item.ID })
	head := &storedItem{ID: "head", Text: "active"}
	if err := persist(head, true, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE writes (kind TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	for label, operation := range map[string]string{"add": "INSERT", "drop": "DELETE", "change": "UPDATE", "payload": "UPDATE OF payload"} {
		query := fmt.Sprintf("CREATE TRIGGER count_%s AFTER %s ON chat_pending_turns BEGIN INSERT INTO writes VALUES ('%s'); END", label, operation, label)
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	var waiters []*storedItem
	for n := range 16 {
		waiters = append(waiters, &storedItem{ID: fmt.Sprintf("queued-%d", n), Text: "waiting"})
		if err := persist(head, true, waiters); err != nil {
			t.Fatal(err)
		}
	}
	assertWrites := func(add, drop, change, payload int64) {
		t.Helper()
		for kind, want := range map[string]int64{"add": add, "drop": drop, "change": change, "payload": payload} {
			var n int64
			if err := db.Table("writes").Where("kind = ?", kind).Count(&n).Error; err != nil || n != want {
				t.Fatalf("%s: got %d want %d: %v", kind, n, want, err)
			}
		}
	}
	assertWrites(16, 0, 0, 0)
	slices.Reverse(waiters)
	if err := persist(head, true, waiters); err != nil {
		t.Fatal(err)
	}
	assertWrites(16, 0, 16, 0)
	head.Text = "checkpoint"
	if err := persist(head, true, waiters[:15]); err != nil {
		t.Fatal(err)
	}
	assertWrites(16, 1, 17, 1)
}

func TestSilentlySkippedFIFOChangeRollsBackReceipt(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db).Fenced()
	head := PendingTurn{ID: "head", Payload: []byte("one")}
	if err := store.Save("session", []PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	waiter := PendingTurn{ID: "next", Payload: []byte("two"), RequestID: "request"}
	for _, op := range []string{"INSERT", "UPDATE"} {
		query := fmt.Sprintf("CREATE TRIGGER skip BEFORE %s ON chat_pending_turns BEGIN SELECT RAISE(IGNORE); END", op)
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
		if err := store.Save("session", []PendingTurn{waiter, head}); !errors.Is(err, ErrPendingSave) {
			t.Fatalf("%s acknowledged: %v", op, err)
		}
		if !store.matches("session", []PendingTurn{head}) {
			t.Fatal("original head changed")
		}
		if receipt, err := store.Receipt(t.Context(), "session", waiter.RequestID, ""); err != nil || receipt != "" {
			t.Fatalf("partial receipt %s: %v", receipt, err)
		}
		if err := db.Exec("DROP TRIGGER skip").Error; err != nil {
			t.Fatal(err)
		}
	}
}
