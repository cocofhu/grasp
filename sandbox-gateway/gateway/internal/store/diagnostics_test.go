package store

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/models"

	"github.com/google/uuid"
)

func TestDiagnosticWatermark(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { assertDiagnosticWatermark(t, testStore(t)) })
	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv("GRASP_TEST_GATEWAY_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("temporary PostgreSQL test database is not configured")
		}
		db, err := database.Open(config.DBConfig{Driver: "postgres", DSN: dsn})
		if err != nil {
			t.Fatal(err)
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = pool.Close() })
		assertDiagnosticWatermark(t, New(db))
	})
}

func TestDiagnosticRetentionCapAndWatermarkRollback(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	now := time.Now().UTC()
	const id = "retention"
	rows := make([]models.DiagnosticEvent, diagnosticEventLimit+3)
	for i := range rows {
		rows[i] = models.DiagnosticEvent{SandboxID: id, Kind: "provision.ready", At: now}
	}
	if err := st.sess(ctx).CreateInBatches(rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	if err := st.sess(ctx).Exec(`CREATE TRIGGER reject_diagnostic_delete BEFORE DELETE ON diagnostic_events
		BEGIN SELECT RAISE(ABORT, 'test rollback'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := st.PruneDiagnosticEvents(ctx, now); err == nil {
		t.Fatal("pruning did not report the write error")
	}
	page, err := st.DiagnosticEvents(ctx, id, 0, 2)
	if err != nil || page.PrunedThrough != 0 || len(page.Events) != 2 || page.Events[0].ID != rows[0].ID {
		t.Fatalf("failed prune advanced the watermark: %+v, %v", page, err)
	}
	if err := st.sess(ctx).Exec("DROP TRIGGER reject_diagnostic_delete").Error; err != nil {
		t.Fatal(err)
	}
	if err := st.PruneDiagnosticEvents(ctx, now); err != nil {
		t.Fatal(err)
	}
	page, err = st.DiagnosticEvents(ctx, id, 0, diagnosticEventLimit)
	if err != nil || page.PrunedThrough != rows[2].ID || len(page.Events) != diagnosticEventLimit || page.HasMore {
		t.Fatalf("cap = %d records, %d removed, more=%v, %v", len(page.Events), page.PrunedThrough, page.HasMore, err)
	}
}

func assertDiagnosticWatermark(t *testing.T, st *Store) {
	t.Helper()
	ctx := t.Context()
	now := time.Now().UTC()
	id, unrelated := uuid.NewString(), uuid.NewString()
	appendEvent := func(id string, at time.Time) {
		t.Helper()
		if err := st.AppendDiagnosticEvent(ctx, models.DiagnosticEvent{SandboxID: id, At: at, Kind: "provision.ready"}); err != nil {
			t.Fatal(err)
		}
	}
	appendEvent(id, now.Add(-16*24*time.Hour))
	appendEvent(unrelated, now)
	appendEvent(id, now)
	page, err := st.DiagnosticEvents(ctx, id, 0, 1)
	if err != nil || len(page.Events) != 1 || !page.HasMore || page.PrunedThrough != 0 {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	pruned := page.Next
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if err := st.AppendDiagnosticEvent(ctx, models.DiagnosticEvent{SandboxID: id, At: now, Kind: "health.checked"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err := st.PruneDiagnosticEvents(ctx, now); err != nil {
		t.Fatal(err)
	}
	page, err = st.DiagnosticEvents(ctx, id, 0, 20)
	if err != nil || len(page.Events) != 6 || page.PrunedThrough != pruned || page.Events[0].ID <= pruned+1 || page.HasMore {
		t.Fatalf("after pruning = %+v, %v", page, err)
	}
	other, err := st.DiagnosticEvents(ctx, unrelated, 0, 20)
	if err != nil || len(other.Events) != 1 || other.PrunedThrough != 0 {
		t.Fatalf("unrelated history = %+v, %v", other, err)
	}
	ctx = context.WithoutCancel(ctx)
	if err := st.PruneDiagnosticEvents(ctx, now.Add(15*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	after, err := st.DiagnosticEvents(ctx, id, 0, 20)
	if err != nil || len(after.Events) != 0 || after.PrunedThrough != page.Next || after.Next != page.Next {
		t.Fatalf("expired history = %+v, %v", after, err)
	}
}
