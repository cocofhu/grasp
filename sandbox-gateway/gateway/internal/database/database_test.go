package database

import (
	"crypto/rand"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/models"

	"github.com/go-sql-driver/mysql"
)

func TestOpenSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(config.DBConfig{Driver: "sqlite", Path: path})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Ping(); err != nil {
		t.Fatal(err)
	}
	_ = sqlDB.Close()
}

func TestOpenSQLiteDefaultPath(t *testing.T) {
	// dialectorFor empty path defaults to gateway.db; use Open with explicit temp
	// to avoid littering cwd — cover empty driver → sqlite via dialectorFor.
	d, err := dialectorFor(config.DBConfig{Driver: "", Path: filepath.Join(t.TempDir(), "a.db")})
	if err != nil {
		t.Fatal(err)
	}
	if d == nil {
		t.Fatal("nil dialector")
	}
}

func TestDialectorForMySQLDSN(t *testing.T) {
	d, err := dialectorFor(config.DBConfig{
		Driver: "mysql",
		DSN:    "user:pass@tcp(localhost:3306)/db?parseTime=true",
	})
	if err != nil {
		t.Fatal(err)
	}
	if d == nil {
		t.Fatal("nil")
	}
}

func TestDialectorForMySQLParts(t *testing.T) {
	d, err := dialectorFor(config.DBConfig{
		Driver:   "MySQL",
		Host:     "db.example",
		User:     "u",
		Password: "p",
		Name:     "sandbox",
		Port:     3307,
		Params:   "charset=utf8mb4",
	})
	if err != nil {
		t.Fatal(err)
	}
	if d == nil {
		t.Fatal("nil")
	}

	dsn, err := mysqlDSN(config.DBConfig{
		Host: "h", User: "u", Password: "pw", Name: "n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dsn, "tcp(h:3306)/n?") {
		t.Fatalf("default port dsn=%q", dsn)
	}
	if !strings.Contains(dsn, "parseTime=True") {
		t.Fatalf("default params: %q", dsn)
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

func TestMySQLMissingFields(t *testing.T) {
	_, err := dialectorFor(config.DBConfig{Driver: "mysql", Host: "h"})
	if err == nil || !strings.Contains(err.Error(), "mysql requires") {
		t.Fatalf("got %v", err)
	}
	_, err = mysqlDSN(config.DBConfig{})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestOpenUnsupported(t *testing.T) {
	_, err := Open(config.DBConfig{Driver: "oracle"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestDialectorForSQLiteEmptyPath(t *testing.T) {
	d, err := dialectorFor(config.DBConfig{Driver: "sqlite", Path: ""})
	if err != nil {
		t.Fatal(err)
	}
	if d == nil {
		t.Fatal("nil dialector")
	}
}

func TestMySQLBaselineResumesAndReopens(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set TEST_MYSQL_DSN to a MySQL test server with CREATE DATABASE privileges")
	}
	options, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid TEST_MYSQL_DSN")
	}
	options.DBName = ""
	admin, err := sql.Open("mysql", options.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close() }()
	name := "gateway_test_" + strings.ToLower(rand.Text())
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec("DROP DATABASE " + name); err != nil {
			t.Error(err)
		}
	}()
	options.DBName, options.ParseTime = name, true
	cfg := config.DBConfig{Driver: "mysql", DSN: options.FormatDSN()}
	if _, err := admin.Exec("CREATE TABLE " + name + ".gateway_schema_v1 (id BIGINT UNSIGNED PRIMARY KEY, installation_id VARCHAR(24) NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	db, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Sandbox{ID: "fixture", Name: "fixture", Status: models.StatusRunning}).Error; err != nil {
		closeDB(db)
		t.Fatal(err)
	}
	identity, err := InstallationID(db)
	if err != nil {
		closeDB(db)
		t.Fatal(err)
	}
	closeDB(db)
	db, err = Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB(db)
	var row models.Sandbox
	if err := db.Take(&row, "id = ?", "fixture").Error; err != nil || row.Status != models.StatusRunning {
		t.Fatalf("sandbox state unavailable after restart: %v", err)
	}
	if got, err := InstallationID(db); err != nil || got != identity {
		t.Fatalf("Gateway identity changed after restart: %q, %v", got, err)
	}
}
