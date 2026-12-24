package httpapi

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/internal/authcore"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func freshHTTPPorts(t *testing.T) (api.Auth, *gorm.DB) {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	return auth.NewService(db, nil).Ports(), db
}
