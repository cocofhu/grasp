package conversationops

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// Move one actual payload offline. Recovery must leave that FIFO untouched,
// settle other old sessions and admit a new request with a durable receipt.
func TestIsolatedRecoveryOfUnreadableQueue(t *testing.T) {
	dir := t.TempDir()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(dir, "svc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	pending := turnqueue.NewPendingStore(db)
	payload := []byte(`{"ID":"broken","Text":"missing payload"}`)
	for id, data := range map[string][]byte{"broken": payload, "healthy": []byte(`{"ID":"healthy","Text":"readable"}`)} {
		if err := pending.Save(id, []turnqueue.PendingTurn{{ID: id, Payload: data}}); err != nil {
			t.Fatal(err)
		}
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(payload))
	path := filepath.Join(dir, "payloads", "sha256", hash[:2], hash)
	if err := os.Rename(path, path+".offline"); err != nil {
		t.Fatal(err)
	}
	rt := blockedAdmissionRuntime(pending, "isolation", func() {})
	rt.RestoreQueuedTurns()
	if !rt.Deferred("broken") || rt.ConversationRecoveryPending("healthy") {
		t.Error("recovery flags crossed sessions")
	}
	if rows, err := pending.ReadQueue(t.Context(), "broken", false); err != nil || len(rows) != 1 || rows[0].ID != "broken" {
		t.Fatal("lost damaged FIFO", err)
	}
	if ok, err := pending.HasPending("healthy"); err != nil || ok {
		t.Error("healthy recovery blocked", err)
	}
	if err := enqueueAndReadReceipt(t.Context(), rt); err != nil {
		t.Error("independent admission failed", err)
	}
	if q := rt.Lookup("other"); q != nil {
		sandboxtest.WaitFor(t, "independent turn", q.Idle)
	}
	if err := os.Rename(path+".offline", path); err != nil {
		t.Fatal(err)
	}
	rt.RestoreQueuedTurns()
	if ok, err := pending.HasPending("broken"); err != nil || ok || rt.ConversationRecoveryPending("broken") {
		t.Fatal("repair could not recover FIFO", err)
	}
}
