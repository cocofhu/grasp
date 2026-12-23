package database_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestOpenSQLiteTestBadParent(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := testSchema.OpenSQLiteTest(filepath.Join(blocker, "nested.db")); err == nil {
		t.Fatal("expected mkdir failure when parent is a file")
	}
}

func TestOpenSQLiteBacksUpExistingDBAndKeepsThree(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "grasp.db")
	db, err := testSchema.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "backup", "*.db")); len(matches) != 0 {
		t.Fatalf("fresh db must not be backed up, got %v", matches)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		database.BackupSQLiteForTest(db, path, base.Add(time.Duration(i)*time.Second))
	}
	_ = database.CloseGormForTest(db)

	matches, _ := filepath.Glob(filepath.Join(dir, "backup", "grasp-*.db"))
	if len(matches) != 3 {
		t.Fatalf("want 3 backups kept, got %v", matches)
	}
	if !strings.HasPrefix(filepath.Base(matches[0]), "grasp-20260101-000002.") {
		t.Fatalf("oldest backups must be pruned first, got %v", matches)
	}
	for _, path := range matches {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("backup permissions for %s: %v", path, err)
		}
	}
	restored, err := testSchema.OpenSQLite(matches[2])
	if err != nil {
		t.Fatal(err)
	}
	var p installationschema.InstallationProfile
	if err := restored.First(&p, "id = ?", installationschema.InstallationID).Error; err != nil {
		t.Fatalf("backup must contain data: %v", err)
	}
}

func TestEnsureWorkspaceSeedsSingletonIdempotently(t *testing.T) {
	db, err := testSchema.OpenSQLite(filepath.Join(t.TempDir(), "default.db"))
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
