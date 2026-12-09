package workspace_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
	"gorm.io/gorm"
)

// syncTokenLedger rebuilds the token ledger from StateRun usage seeded
// directly by a test.
func syncTokenLedger(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := ledgertest.Sync(db); err != nil {
		t.Fatal(err)
	}
}

func seedLedger(t *testing.T, db *gorm.DB, rows ...ledgertest.Event) {
	t.Helper()
	if err := ledgertest.CreateEvents(db, rows); err != nil {
		t.Fatal(err)
	}
}
