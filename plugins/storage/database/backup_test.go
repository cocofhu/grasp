package database_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func reopenSQLite(t *testing.T, path, root string) string {
	t.Helper()
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverSQLite, Path: path}
	db, err := databasetest.OpenWithFiles(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	id := database.TenantID(db)
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	return id
}

func snapshots(t *testing.T, dir string, want int) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "backup", "grasp-*.db"))
	if err != nil || len(files) != want {
		t.Fatalf("expected %d backups, found %v: %v", want, files, err)
	}
	return files
}

func TestSQLiteBackupRetentionByInstallation(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.db")
	id := reopenSQLite(t, first, first+"-files")
	if id != reopenSQLite(t, "file:"+first+"?mode=rw", first+"-files") {
		t.Fatal("installation identity changed")
	}
	original := snapshots(t, dir, 1)[0]
	legacy := filepath.Join(dir, "backup", "grasp-20240101-000000.000000000-123.db")
	data, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, data, 0o600); err != nil {
		t.Fatal(err)
	}

	second := filepath.Join(dir, "second.db")
	if id == reopenSQLite(t, second, second+"-files") {
		t.Fatal("expected two distinct installations")
	}
	for range 4 {
		reopenSQLite(t, second+"?_busy_timeout=5000", second+"-files")
	}
	snapshots(t, dir, 5) // First, legacy, and three from the second installation.
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("lost the first installation's backup: %v", err)
	}
	if id != reopenSQLite(t, legacy, legacy+"-files") {
		t.Fatal("legacy backup did not restore the original installation")
	}
}

func TestSQLiteBackupRetentionAfterRestore(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "grasp.db")
	id := reopenSQLite(t, first, first+"-files")
	reopenSQLite(t, first, first+"-files")
	backup := snapshots(t, dir, 1)[0]
	data, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	for _, restored := range []string{filepath.Join(dir, "copy.db"), filepath.Join(other, "grasp.db")} {
		if err := os.WriteFile(restored, data, 0o600); err != nil {
			t.Fatal(err)
		}
		for range 4 {
			if id != reopenSQLite(t, restored, restored+"-files") {
				t.Fatal("restored installation identity changed")
			}
		}
	}
	snapshots(t, dir, 4)
	snapshots(t, other, 3)
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("restore pruned the original backup: %v", err)
	}
}
