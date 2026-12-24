package database_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

var testSchema = database.NewSchema(serverschema.ProductID, databasetest.Tables(), serverschema.SeedInstallation, serverschema.TenantID)

func TestOpenFileInitializesSchema(t *testing.T) {
	db, err := testSchema.Open(databasetest.SQLite(filepath.Join(t.TempDir(), "x.db")))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = database.Close(db) }()
	for _, m := range databasetest.Tables() {
		if !db.Migrator().HasTable(m) {
			t.Errorf("table missing for %T", m)
		}
	}
}

func TestConfiguredPayloadRootSurvivesDatabaseReopen(t *testing.T) {
	dir := t.TempDir()
	cfg := databasetest.SQLite(filepath.Join(dir, "grasp.db"))
	root := filepath.Join(dir, "persistent", "payloads")
	db, err := databasetest.OpenWithFiles(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&artifactschema.Artifact{ID: "restart", Kind: "markdown", Content: "persistent report"}).Error; err != nil {
		t.Fatal(err)
	}
	_ = database.Close(db)
	db, err = databasetest.OpenWithFiles(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	var artifact artifactschema.Artifact
	if err = db.First(&artifact, "id = ?", "restart").Error; err != nil || artifact.Content != "persistent report" {
		t.Fatalf("reopen=%+v err=%v", artifact, err)
	}
}

func TestOpenSQLiteTestClonesSchema(t *testing.T) {
	db, err := databasetest.OpenClone(filepath.Join(t.TempDir(), "clone.db"))
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer func() { _ = database.Close(db) }()
	for _, m := range databasetest.Tables() {
		if !db.Migrator().HasTable(m) {
			t.Errorf("table missing for %T", m)
		}
	}
	if err := db.Create(&conversationschema.Conversation{ID: "cloned", ProjectID: "project", UserID: "alice", Status: sessionstate.Running}).Error; err != nil {
		t.Fatalf("insert into cloned schema: %v", err)
	}
}

func TestOpenMemory(t *testing.T) {
	db, err := testSchema.Open(databasetest.SQLite(":memory:"))
	if err != nil {
		t.Fatalf("open memory: %v", err)
	}
	defer func() { _ = database.Close(db) }()
	if !db.Migrator().HasTable(&conversationschema.Conversation{}) {
		t.Fatal("session table missing in memory db")
	}
}

func TestOpenWithExistingQueryAndBadPath(t *testing.T) {
	// A dsn that already carries query params skips the default-append branch.
	db, err := testSchema.Open(databasetest.SQLite(":memory:?cache=shared&_foreign_keys=on"))
	if err != nil {
		t.Fatalf("open with query: %v", err)
	}
	defer func() { _ = database.Close(db) }()
	if !db.Migrator().HasTable(&conversationschema.Conversation{}) {
		t.Fatal("migrate failed for dsn with query")
	}
	// An unwritable path surfaces an open error rather than panicking.
	if _, err := testSchema.Open(databasetest.SQLite("/nonexistent-root-dir-xyz/nested/db.sqlite")); err == nil {
		t.Error("expected open error for unwritable path")
	}
}

func TestOpenMySQLEmptyDSN(t *testing.T) {
	if _, err := testSchema.Open(config.DatabaseConfig{Driver: "mysql", DSN: ""}); err == nil {
		t.Fatal("expected error for empty mysql DSN")
	}
	if _, err := testSchema.Open(config.DatabaseConfig{Driver: "mysql", DSN: "   "}); err == nil {
		t.Fatal("expected error for whitespace mysql DSN")
	}
	if _, err := testSchema.Open(config.DatabaseConfig{Driver: "mysql", DSN: "user:pass@tcp(127.0.0.1:1)/db?timeout=1s"}); err == nil {
		t.Fatal("unreachable mysql should fail open")
	}
}

func TestDeploymentDatabaseRequiresNetworkDriver(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{"", "sqlite"} {
		if db, err := testSchema.Open(config.DatabaseConfig{Driver: driver}); err == nil || db != nil {
			t.Fatalf("unexpected file database for driver %q", driver)
		}
	}
}

func TestOpenSQLiteFixture(t *testing.T) {
	db, err := testSchema.Open(databasetest.SQLite(":memory:"))
	if err != nil {
		t.Fatalf("open sqlite via Open: %v", err)
	}
	defer func() { _ = database.Close(db) }()
	if !db.Migrator().HasTable(&conversationschema.Conversation{}) {
		t.Fatal("session table missing")
	}
}

func TestOpenPostgresRejectsInvalidDSN(t *testing.T) {
	for _, dsn := range []string{" ", "postgresql://user:test-password@db:invalid/grasp"} {
		db, err := testSchema.Open(config.DatabaseConfig{Driver: "postgres", DSN: dsn})
		if db != nil || err == nil || !strings.Contains(err.Error(), "database.dsn") || strings.Contains(err.Error(), "test-password") {
			t.Fatalf("invalid PostgreSQL connection: db=%v err=%v", db, err)
		}
	}
}

func TestOpenRejectsUnknownDriver(t *testing.T) {
	db, err := testSchema.Open(config.DatabaseConfig{Driver: "invalid"})
	if db != nil || err == nil || !strings.Contains(err.Error(), "unsupported database.driver") {
		t.Fatalf("invalid driver: db=%v err=%v", db, err)
	}
}
