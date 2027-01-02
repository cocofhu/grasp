package preview

import (
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	return databasetest.Temporary(t)
}
