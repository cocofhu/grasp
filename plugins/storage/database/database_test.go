package database_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

var testSchema = database.NewSchema(databasetest.Tables(), serverschema.Seed)

func TestOpenInitializesSchema(t *testing.T) {
	db, err := testSchema.Open(databasetest.Postgres(t))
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
	cfg := databasetest.Postgres(t)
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
	for _, driver := range []config.DatabaseDriver{"", "file"} {
		if db, err := testSchema.Open(config.DatabaseConfig{Driver: driver}); err == nil || db != nil || !strings.Contains(err.Error(), "unsupported database.driver") {
			t.Fatalf("expected unsupported driver %q, got %v", driver, err)
		}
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
