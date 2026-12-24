package database

import (
	"net/url"
	"strings"
	"testing"

	"sandbox-gateway/internal/config"
)

func TestRejectFileDatabase(t *testing.T) {
	for _, driver := range []string{"", "sqlite"} {
		if _, err := dialectorFor(config.DBConfig{Driver: driver}); err == nil {
			t.Fatalf("unexpected file database for driver %q", driver)
		}
	}
}

func TestDialectorUnsupported(t *testing.T) {
	_, err := dialectorFor(config.DBConfig{Driver: "invalid"})
	if err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("got %v", err)
	}
}

func TestPostgresConnectionConfig(t *testing.T) {
	for _, dsn := range []string{" ", "postgresql://user:test-password@db:invalid/gateway"} {
		db, err := Open(config.DBConfig{Driver: "postgres", DSN: dsn})
		if db != nil || err == nil || !strings.Contains(err.Error(), "database.dsn") || strings.Contains(err.Error(), "test-password") {
			t.Fatalf("invalid PostgreSQL connection: db=%v err=%v", db, err)
		}
	}
	// An empty socket directory gives a valid DSN that cannot connect.
	dsn := "postgresql:///gateway?" + (url.Values{"host": {t.TempDir()}, "sslmode": {"disable"}}).Encode()
	db, err := Open(config.DBConfig{Driver: "postgres", DSN: dsn})
	if db != nil || err == nil || !strings.Contains(err.Error(), "open postgres") {
		t.Fatalf("unavailable PostgreSQL connection: db=%v err=%v", db, err)
	}
}

func TestOpenUnsupported(t *testing.T) {
	_, err := Open(config.DBConfig{Driver: "oracle"})
	if err == nil {
		t.Fatal("expected error")
	}
}
