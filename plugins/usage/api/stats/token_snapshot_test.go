package stats

import (
	"path/filepath"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func TestLedgerReplacementBetweenPages(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{databasetest.SQLiteDriver, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			cfg := databasetest.Config(driver, filepath.Join(t.TempDir(), "ledger.db"))
			switch driver {
			case config.DatabaseDriverMySQL:
				cfg.DSN = databasetest.MySQLDSN(t)
			case config.DatabaseDriverPostgres:
				cfg.DSN = databasetest.PostgresDSN(t)
			}
			db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			checkLedgerReplacementBetweenPages(t, db)
		})
	}
}

func checkLedgerReplacementBetweenPages(t *testing.T, db *gorm.DB) {
	// The test finalizes the report synchronously on a second connection
	// while the first connection still owns the read snapshot.
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(2)
	writer := ledgertest.Writer(db)
	save := func(n int64, partial bool) {
		writer.Report(t.Context(), usageinput.Report{ID: "op", SessionID: "target", Source: tokens.TokenLedgerSourceConversation, Partial: partial, Usage: &tokens.TokenUsage{InputTokens: n}})
	}
	save(10, true)
	for left := api.EventPageSize - 1; left > 0; {
		batch := make([]ledgertest.Event, min(left, 100))
		for i := range batch {
			batch[i].SessionID = "other"
			batch[i].Source = tokens.TokenLedgerSourceConversation
		}
		seedLedger(t, db, batch...)
		left -= len(batch)
	}
	var updated atomic.Bool
	if err := db.Callback().Query().After("gorm:after_query").Register("test:finalize", func(tx *gorm.DB) {
		if tx.Statement.Table == "token_usage_events" && updated.CompareAndSwap(false, true) {
			save(20, false)
		}
	}); err != nil {
		t.Fatal(err)
	}
	read := func() int64 {
		rows, err := testStats(db).loadLedgerTokenUsageRows(t.Context(), GlobalTokenStatsQuery{}, nil, pricing.Table{})
		if err != nil {
			t.Fatal(err)
		}
		var n int64
		for _, r := range rows {
			if r.SessionID == "target" {
				n += r.InputTokens
			}
		}
		return n
	}
	n, after := read(), read()
	if !updated.Load() || after != 20 {
		t.Fatalf("bad test setup %v %d", updated.Load(), after)
	}
	if n != 10 {
		t.Errorf("one operation changed from 10 to 20, overlapping scan returned %d, next scan %d", n, after)
	}
}
