package turnqueue

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

func TestReceiptLookupSurvivesQueueDrainAndIsScoped(t *testing.T) {
	ctx := t.Context()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "receipts.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"one", "two"} {
		if err := db.Create(&turnqueueschema.ChatReceipt{SessionID: id, RequestID: "same", TurnID: "turn-" + id, Digest: "original"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"one", "two"} {
		store := NewPendingStore(db)
		for _, sig := range []string{"original", ""} {
			if got, err := store.Receipt(ctx, id, "same", sig); err != nil || got != "turn-"+id {
				t.Fatalf("lookup %q, %v", got, err)
			}
		}
		if _, err := store.Receipt(ctx, id, "same", "different"); err == nil {
			t.Fatal("conflicting request accepted")
		}
		if err := DeleteReceipts(db, id); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Receipt(ctx, id, "same", ""); err != nil || got != "" {
			t.Fatalf("deleted receipt %q, %v", got, err)
		}
	}
	if _, err := NewPendingStore(nil).Receipt(ctx, "session", "same", ""); err == nil {
		t.Fatal("missing database must never confirm absence")
	}
	if _, err := NewPendingStore(db).Receipt(cancelledReceiptContext(ctx), "session", "same", ""); err == nil {
		t.Fatal("unavailable lookup must not authorize a retry")
	}
}
func cancelledReceiptContext(parent context.Context) context.Context {
	ctx, cancel := context.WithCancel(parent)
	cancel()
	return ctx
}
