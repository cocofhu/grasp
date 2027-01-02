package app

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	return databasetest.Temporary(t)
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
