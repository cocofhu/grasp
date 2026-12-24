package databasetest

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/storage/database"
)

// TemporarySQLite starts with the current schema and closes on test cleanup.
func TemporarySQLite(t testing.TB) *gorm.DB {
	t.Helper()
	db, err := OpenSQLiteTest(filepath.Join(t.TempDir(), "svc.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Close(db)
	})
	return db
}
