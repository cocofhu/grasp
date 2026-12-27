// Package dbtest provisions isolated PostgreSQL schemas for gateway tests.
package dbtest

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/config"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Postgres creates a private test schema and sets the Gateway DSN for this test.
func Postgres(t *testing.T) (config.DBConfig, *pgx.Conn) {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN to a PostgreSQL test database URI")
	}
	uri, err := url.Parse(dsn)
	if err != nil || (uri.Scheme != "postgres" && uri.Scheme != "postgresql") {
		t.Fatal("TEST_POSTGRES_DSN must be a PostgreSQL URI")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect to PostgreSQL test database: %v", err)
	}
	schema := pgx.Identifier{"gateway_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		defer func() { _ = conn.Close(ctx) }()
		if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema.Sanitize()+" CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema.Sanitize()); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "SELECT set_config('search_path', $1, false)", schema[0]); err != nil {
		t.Fatal(err)
	}
	query := uri.Query()
	query.Set("search_path", schema[0])
	uri.RawQuery = query.Encode()
	t.Setenv("SBGW_DB_DRIVER", "postgres")
	t.Setenv("SBGW_DB_DSN", uri.String())
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Database, conn
}
