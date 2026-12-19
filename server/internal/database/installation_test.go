package database_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
)

func TestOpenFreshSeedsWorkspaceAndReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grasp.db")
	db, err := testSchema.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	var ws models.InstallationProfile
	if err := db.First(&ws, "id = ?", models.InstallationID).Error; err != nil {
		t.Fatalf("workspace not seeded: %v", err)
	}
	_ = database.CloseGormForTest(db)
	db, err = testSchema.OpenSQLite(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	var n int64
	db.Model(&models.InstallationProfile{}).Count(&n)
	if n != 1 {
		t.Fatalf("want 1 workspace, got %d", n)
	}
}
