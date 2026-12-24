package database_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestOpenFreshSeedsWorkspaceAndReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grasp.db")
	db, err := testSchema.Open(databasetest.SQLite(path))
	if err != nil {
		t.Fatal(err)
	}
	var ws installationschema.InstallationProfile
	if err := db.First(&ws, "id = ?", installationschema.InstallationID).Error; err != nil {
		t.Fatalf("workspace not seeded: %v", err)
	}
	_ = database.CloseGormForTest(db)
	db, err = testSchema.Open(databasetest.SQLite(path))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	var n int64
	db.Model(&installationschema.InstallationProfile{}).Count(&n)
	if n != 1 {
		t.Fatalf("want 1 workspace, got %d", n)
	}
}
