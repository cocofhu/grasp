package preview

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"gorm.io/gorm"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "svc.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	return db
}
