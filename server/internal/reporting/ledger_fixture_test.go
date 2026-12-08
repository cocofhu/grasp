package reporting

import (
	"testing"

	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
	"gorm.io/gorm"
)

func syncTokenLedger(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := ledgertest.Sync(db); err != nil {
		t.Fatal(err)
	}
}
