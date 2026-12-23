package store_test

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestCreationKeyFollowsSessionTransaction(t *testing.T) {
	ctx := t.Context()
	store := projectRecords(t)
	row := api.Session{ID: "a", UserID: "u", Status: sessionstate.Closed}
	if err := store.CreateSessionWithKey(ctx, "key", &row); err == nil {
		t.Fatal("duplicate session ID committed")
	}
	if id, err := store.CreationSessionID(ctx, "key", ""); id != "" || err != nil {
		t.Fatalf("failed creation reserved the key: %q %v", id, err)
	}
	row.ID = "fresh"
	if err := store.CreateSessionWithKey(ctx, "key", &row); err != nil {
		t.Fatal(err)
	}
	rejected := errors.New("receipt delete failed")
	fail := func(context.Context, *gorm.DB, string) error { return rejected }
	if err := store.DeleteSessionRows(ctx, &row, fail); !errors.Is(err, rejected) {
		t.Fatalf("expected rollback, got %v", err)
	}
	if id, err := store.CreationSessionID(ctx, "key", ""); id != row.ID || err != nil {
		t.Fatalf("failed deletion invalidated the key: %q %v", id, err)
	}
	if _, err := store.Require(row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
}

func TestRevokedGrantBlocksStaleTransition(t *testing.T) {
	store := projectRecords(t)
	row, err := store.Load("a")
	if err != nil {
		t.Fatal(err)
	}
	next := *row
	next.Status = sessionstate.Closed
	row.ToolToken = "different"
	if changed, err := store.TransitionChat(t.Context(), row, &next); err != nil || changed {
		t.Fatalf("wrong tool grant changed the session: %t %v", changed, err)
	}
}

func TestCreationReservationSurvivesFailedPublication(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { checkPendingCreation(t, projectRecords(t)) })
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			cfg := config.DatabaseConfig{Driver: fixture.driver, DSN: fixture.dsn(t)}
			db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			records := store.NewRecords(db)
			if err := records.CreateSession(&api.Session{ID: "a", UserID: "u", Status: sessionstate.Closed}); err != nil {
				t.Fatal(err)
			}
			checkPendingCreation(t, records)
		})
	}
}

func checkPendingCreation(t *testing.T, records *store.Records) {
	t.Helper()
	ctx := t.Context()
	if err := records.ReserveCreation(ctx, "request", "original"); err != nil {
		t.Fatal(err)
	}
	if err := records.ReserveCreation(ctx, "request", "changed"); err == nil {
		t.Fatal("different checkout replaced a pending request")
	}
	row := api.Session{ID: "fresh", UserID: "u", Status: sessionstate.Closed, CreateDigest: "changed"}
	if err := records.CreateSessionWithKey(ctx, "request", &row); err == nil {
		t.Fatal("direct creation replaced a pending request")
	}
	row.ID, row.CreateDigest = "a", "original"
	if err := records.CreateSessionWithKey(ctx, "request", &row); err == nil {
		t.Fatal("duplicate session ID committed")
	}
	if id, err := records.CreationSessionID(ctx, "request", "original"); id != "" || err != nil {
		t.Fatalf("reservation lost on rollback: %q %v", id, err)
	}
	row.ID = "fresh"
	if err := records.CreateSessionWithKey(ctx, "request", &row); err != nil {
		t.Fatal(err)
	}
	if err := records.ReserveCreation(ctx, "request", "original"); err == nil {
		t.Fatal("published request allowed a new checkout")
	}
	if err := records.DeleteSessionRows(ctx, &row, func(context.Context, *gorm.DB, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := records.CreationSessionID(ctx, "request", "original"); err == nil {
		t.Fatal("deleted session became pending again")
	}
	if err := records.ReserveCreation(ctx, "request", "original"); err == nil {
		t.Fatal("deleted session allowed a second reservation")
	}
}
