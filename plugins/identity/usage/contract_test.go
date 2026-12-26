package tokenledger_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/usage/api"
	ledgerqueries "github.com/cocofhu/grasp/plugins/identity/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestMemoryLedgerContract(t *testing.T) {
	ledgertest.RunContractTests(t, func(*testing.T) ledgertest.Ledger {
		return ledgertest.NewFake()
	})
}

func TestSQLiteLedgerContract(t *testing.T) {
	ledgertest.RunContractTests(t, func(t *testing.T) ledgertest.Ledger {
		t.Helper()
		db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "ledger.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := database.Close(db); err != nil {
				t.Error(err)
			}
		})
		return struct {
			usageinput.Reporter
			api.Reader
		}{Reporter: ledgertest.Writer(db), Reader: ledgerqueries.ReaderFor(db)}
	})
}
