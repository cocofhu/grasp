package database_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/dbtest"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestPostgresStartupWaitsForSchemaLock(t *testing.T) {
	cfg, conn := dbtest.Postgres(t)
	if _, err := conn.Exec(t.Context(), "SELECT pg_advisory_lock(hashtext('grasp.schema.startup'), hashtext(current_schema()::text))"); err != nil {
		t.Fatal(err)
	}
	uri, err := url.Parse(cfg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	query := uri.Query()
	query.Set("lock_timeout", "300ms")
	uri.RawQuery = query.Encode()
	cfg.DSN = uri.String()
	db, err := database.Open(cfg)
	if db != nil {
		pool, _ := db.DB()
		_ = pool.Close()
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		t.Fatalf("startup should wait for the schema lock: %v", err)
	}
	var exists bool
	if err := conn.QueryRow(t.Context(), "SELECT to_regclass('sandboxes') IS NOT NULL").Scan(&exists); err != nil || exists {
		t.Fatalf("sandboxes table created while schema lock was held: exists=%v err=%v", exists, err)
	}
}

func TestPostgresSandboxPersistence(t *testing.T) {
	cfg, conn := dbtest.Postgres(t)
	ctx := t.Context()
	open := func() (*store.Store, func() error) {
		t.Helper()
		db, err := database.Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = pool.Close() })
		return store.New(db), pool.Close
	}

	st, closeStore := open()
	sb := &models.Sandbox{ID: "test", Name: "sbx-test", Status: models.StatusCreating}
	sb.SetLabels(map[string]string{"owner": "test"})
	if err := st.Create(ctx, sb); err != nil {
		t.Fatal(err)
	}
	changed, err := st.TransitionStatus(ctx, sb.ID, models.StatusCreating, models.StatusRunning, "")
	if err != nil || !changed {
		t.Fatalf("sandbox transition: changed=%v err=%v", changed, err)
	}
	if err := closeStore(); err != nil {
		t.Fatal(err)
	}

	st, _ = open()
	rows, err := st.List(ctx, store.ListFilter{Labels: map[string]string{"owner": "test"}})
	if err != nil || len(rows) != 1 || rows[0].ID != sb.ID || rows[0].Status != models.StatusRunning {
		t.Fatalf("sandbox metadata after restart: rows=%+v err=%v", rows, err)
	}
	if _, err := conn.Exec(ctx, "DROP TABLE gateway_bootstrap"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "ALTER TABLE sandboxes ADD COLUMN purpose text"); err != nil {
		t.Fatal(err)
	}
	wrongDB, err := database.Open(cfg)
	if err == nil {
		pool, _ := wrongDB.DB()
		_ = pool.Close()
		t.Fatal("opened a schema containing Grasp's sandbox column")
	}
	if !strings.Contains(err.Error(), "empty sandbox-gateway database") {
		t.Fatalf("unexpected error for a shared database: %v", err)
	}
}

func TestPostgresSchemaSnapshot(t *testing.T) {
	cfg, _ := dbtest.Postgres(t)
	database.CheckSnapshotForTest(t, cfg)
}
