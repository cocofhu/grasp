package database_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
)

func TestOpenSQLiteTestBadParent(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := databasetest.OpenClone(filepath.Join(blocker, "nested.db")); err == nil {
		t.Fatal("expected mkdir failure when parent is a file")
	}
}

func TestEnsureWorkspaceSeedsSingletonIdempotently(t *testing.T) {
	db, err := testSchema.Open(databasetest.SQLite(filepath.Join(t.TempDir(), "default.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&installationschema.InstallationProfile{}).Where("id = ?", installationschema.InstallationID).
		Update("name", "Renamed").Error; err != nil {
		t.Fatal(err)
	}
	if err := serverschema.SeedInstallation(db); err != nil {
		t.Fatal(err)
	}
	var ws []installationschema.InstallationProfile
	db.Find(&ws)
	if len(ws) != 1 || ws[0].ID != installationschema.InstallationID || ws[0].Name != "Renamed" {
		t.Fatalf("workspace seed must keep the existing singleton, got %+v", ws)
	}
}
