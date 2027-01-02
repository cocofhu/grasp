package database

import (
	"bytes"
	"net/url"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/config"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

func TestRejectFileDatabase(t *testing.T) {
	for _, driver := range []string{"", "file"} {
		if _, err := dialectorFor(config.DBConfig{Driver: driver}); err == nil || !strings.Contains(err.Error(), "unsupported database.driver") {
			t.Fatalf("expected unsupported driver %q, got %v", driver, err)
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

func TestQueryLoggerDoesNotRenderPrivateState(t *testing.T) {
	previous := log.Logger
	defer func() { log.Logger = previous }()
	var output bytes.Buffer
	log.Logger = zerolog.New(&output)
	trace := queryLogger{}
	render := func() (string, int64) { t.Fatal("rendered private SQL arguments"); return "", 0 }
	trace.Trace(t.Context(), time.Now(), render, gorm.ErrRecordNotFound)
	if output.Len() != 0 {
		t.Fatal("expected absence logged as failure")
	}
	trace.Trace(t.Context(), time.Now(), render, &pgconn.PgError{Code: "23505", Message: "private-row"})
	trace.Trace(t.Context(), time.Now().Add(-2*time.Second), render, nil)
	logs := output.String()
	if !strings.Contains(logs, "23505") || !strings.Contains(logs, "slow gateway database query") || strings.Contains(logs, "private-row") {
		t.Fatal("missing or unsafe database diagnostics")
	}
}
