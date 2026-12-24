package database

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var updateSnapshot = flag.Bool("update", false, "update the gateway schema snapshots")

func CheckSnapshotForTest(t *testing.T, cfg config.DBConfig) {
	t.Helper()
	dialect, err := dialectorFor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	checkSnapshot(t, dialect)
}

func checkSnapshot(t *testing.T, dialect gorm.Dialector) {
	t.Helper()
	db, err := gorm.Open(dialect)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB(db)
	if err := db.Migrator().CreateTable(&bootstrap{}, &models.Sandbox{}); err != nil {
		t.Fatal(err)
	}
	tables, err := readCatalog(db)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := json.MarshalIndent(tables, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	snapshot = append(snapshot, '\n')
	path := filepath.Join("testdata", "schema", db.Name()+".json")
	if *updateSnapshot {
		if err := os.WriteFile(path, snapshot, 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if expected, err := os.ReadFile(path); err != nil || string(expected) != string(snapshot) {
		t.Fatalf("%s differs from the generated gateway schema: %v\n%s", path, err, snapshot)
	}
}

func TestSQLiteSchemaSnapshot(t *testing.T) {
	checkSnapshot(t, sqlite.Open(filepath.Join(t.TempDir(), "gateway.db")))
}

func TestMySQLSchemaSnapshot(t *testing.T) {
	CheckSnapshotForTest(t, mysqlTestDatabase(t))
}
