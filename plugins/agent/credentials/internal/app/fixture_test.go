package app

import (
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/storage/database"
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

func setCredentialKey(t *testing.T) {
	t.Helper()
	credentialtest.SetKey(t)
}

func testAccess(n int, expiry time.Time) string { return credentialtest.CodexAccess(n, expiry) }
func testIDToken() string                       { return credentialtest.CodexIDToken() }

func testCodexLogin(t *testing.T, access, refresh string) string {
	t.Helper()
	return credentialtest.CodexLogin(t, access, refresh)
}
