// Package databasetest provides database fixtures for integration tests.
package databasetest

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PostgresDSN returns a DSN for a schema isolated to the test and skips when
// the integration database is not configured.
func PostgresDSN(t *testing.T) string {
	t.Helper()
	return postgresDSN(t)
}

func postgresDSN(t testing.TB) string {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN or run the command with scripts/with-test-postgres.sh")
	}
	uri, err := url.Parse(dsn)
	if err != nil || (postgresURLScheme(uri.Scheme) != postgresSchemeShort && postgresURLScheme(uri.Scheme) != postgresSchemeLong) {
		t.Fatal("TEST_POSTGRES_DSN must be a PostgreSQL URI")
	}
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatalf("connect to PostgreSQL test database: %v", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	schema := pgx.Identifier{"grasp_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")}
	if _, err := conn.Exec(t.Context(), "CREATE SCHEMA "+schema.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cleanup, err := pgx.Connect(ctx, dsn)
		if err != nil {
			t.Errorf("connect to drop test schema: %v", err)
			return
		}
		defer func() { _ = cleanup.Close(ctx) }()
		if _, err := cleanup.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema.Sanitize()+" CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})
	query := uri.Query()
	query.Set("search_path", schema[0])
	uri.RawQuery = query.Encode()
	return uri.String()
}
