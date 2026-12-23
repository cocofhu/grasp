package turnqueue

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestPostgresFirstAdmissionSerializesEmptyQueue(t *testing.T) {
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	first := []PendingTurn{{ID: "a", RequestID: "req-a", Payload: []byte("a")}}
	second := []PendingTurn{{ID: "b", RequestID: "req-b", Payload: []byte("b")}}
	// Before A commits, B sees an empty queue even under SELECT FOR UPDATE.
	// Bound the wait for B's transaction without depending on goroutine timing.
	err = db.Transaction(func(a *gorm.DB) error {
		if err := NewPendingStore(a).Fenced().Save("session", first); err != nil {
			return err
		}
		blocked := db.Transaction(func(b *gorm.DB) error {
			if err := b.Exec("SET LOCAL lock_timeout = '150ms'").Error; err != nil {
				return err
			}
			return NewPendingStore(b).Fenced().Save("session", second)
		})
		var pg *pgconn.PgError
		if !errors.As(blocked, &pg) || pg.Code != "55P03" {
			t.Fatalf("second admission bypassed first writer: %v", blocked)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	store := NewPendingStore(db)
	if err := store.Fenced().Save("session", second); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale admission: %v", err)
	}
	if !store.matches("session", first) {
		t.Fatal("first admission lost")
	}
	for request, want := range map[string]string{"req-a": "a", "req-b": ""} {
		if got, err := store.Receipt(t.Context(), "session", request, ""); err != nil || got != want {
			t.Fatalf("receipt %q = %q, %v", request, got, err)
		}
	}
}
