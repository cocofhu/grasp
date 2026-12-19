package tokenledger_test

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/tokenledger/internal/store"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

func TestRecorderSurvivesFailureRestartAndUncertainCommit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "accounting.db")
	checkRecorderRestart(t, dir, func() (*gorm.DB, error) { return databasetest.OpenSQLite(path) })
}

func TestPostgresRecorderSurvivesFailureRestartAndUncertainCommit(t *testing.T) {
	cfg := config.DatabaseConfig{Driver: "postgres", DSN: databasetest.PostgresDSN(t)}
	dir := t.TempDir()
	checkRecorderRestart(t, dir, func() (*gorm.DB, error) {
		return databasetest.OpenWithFiles(cfg, filepath.Join(dir, "payloads"))
	})
}

func checkRecorderRestart(t *testing.T, dir string, open func() (*gorm.DB, error)) {
	t.Helper()
	db, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	journal := filepath.Join(dir, "journal")
	r, err := ledgertest.Start(db, journal)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var blocked atomic.Bool
	blocked.Store(true)
	if err := db.Callback().Create().Before("gorm:create").Register("accounting-outage", func(tx *gorm.DB) {
		if blocked.Load() && tx.Statement.Table == "token_usage_events" {
			tx.AddError(errors.New("database unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	ledgertest.Record(db, ledgertest.Entry{ID: "actual-turn", Source: "conversation", Usage: &models.TokenUsage{InputTokens: 20, CacheReadTokens: 30}})
	ledgertest.Record(db, ledgertest.Entry{ID: "actual-turn", Source: "conversation", Partial: true, Usage: &models.TokenUsage{InputTokens: 10}})
	if got := ledgertest.Pending(db); got != 1 {
		t.Fatalf("pending=%d want 1", got)
	}
	var receipts int64
	if err := db.Model(&store.TokenUsageReport{}).Count(&receipts).Error; err != nil || receipts != 0 {
		t.Fatalf("failed transaction kept receipt: %d err=%v", receipts, err)
	}
	files, err := filepath.Glob(filepath.Join(journal, "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%v err=%v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	// A new process only has the database and durable journal, no old memory.
	db2, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db2) }()
	r2, err := ledgertest.Start(db2, journal)
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	assertLedgerTotal(t, db2, 1, 50)
	if got := ledgertest.Pending(db2); got != 0 {
		t.Fatalf("pending after restart=%d", got)
	}
	// Simulate a successful SQL commit followed by a crash before unlink.
	if err := os.WriteFile(files[0], raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r2.Flush()
	ledgertest.Record(db2, ledgertest.Entry{ID: "actual-turn", Source: "conversation", Usage: &models.TokenUsage{InputTokens: 20, CacheReadTokens: 30}})
	assertLedgerTotal(t, db2, 1, 50)
	if err := os.WriteFile(filepath.Join(journal, ".report-interrupted"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r2.Flush()
	assertLedgerTotal(t, db2, 1, 50)
}

func assertLedgerTotal(t *testing.T, db *gorm.DB, count int, total int64) {
	t.Helper()
	var rows []store.TokenUsageEvent
	if err := db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != count || sumRows(rows) != total {
		t.Fatalf("rows=%+v want count=%d total=%d", rows, count, total)
	}
}

func TestRecordConcurrentReplayAndIncompleteUpgrade(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "receipts.db"))
	if err != nil {
		t.Fatal(err)
	}
	entry := ledgertest.Entry{ID: "one-op", Source: "conversation", Partial: true}
	ledgertest.Record(db, entry)
	assertLedgerTotal(t, db, 0, 0)
	entry.Usage = &models.TokenUsage{InputTokens: 10}
	ledgertest.Record(db, entry)
	assertLedgerTotal(t, db, 1, 10)
	entry.Partial = false
	entry.Usage = &models.TokenUsage{InputTokens: 30, OutputTokens: 7}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { ledgertest.Record(db, entry) })
	}
	wg.Wait()
	assertLedgerTotal(t, db, 1, 37)
	// A stale provisional report must never overwrite the completed one.
	ledgertest.Record(db, ledgertest.Entry{ID: "one-op", Source: "conversation", Partial: true, Usage: &models.TokenUsage{InputTokens: 10}})
	assertLedgerTotal(t, db, 1, 37)
	var receipts []store.TokenUsageReport
	if err := db.Find(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 1 || !receipts[0].Reported || receipts[0].Partial {
		t.Fatalf("receipts=%+v", receipts)
	}
}

func TestIdempotencyDoesNotDependOnDriverRowsAffected(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "matched.db"))
	if err != nil {
		t.Fatal(err)
	}
	// MySQL clientFoundRows can report a matched duplicate as one row. The
	// durable receipt, rather than this driver-specific count, must dedupe it.
	if err := db.Callback().Create().After("gorm:create").Register("matched-rows", func(tx *gorm.DB) {
		if tx.Statement.Table == "token_usage_reports" {
			tx.RowsAffected = 1
		}
	}); err != nil {
		t.Fatal(err)
	}
	entry := ledgertest.Entry{ID: "same-operation", Source: "conversation", Usage: &models.TokenUsage{InputTokens: 12}}
	ledgertest.Record(db, entry)
	ledgertest.Record(db, entry)
	assertLedgerTotal(t, db, 1, 12)
}

func TestRecorderRetriesMemoryReportsWhenOnlySQLRecovers(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "memory-recovery.db"))
	if err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(t.TempDir(), "journal")
	r, err := ledgertest.Start(db, journal)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// A non-directory deterministically prevents journal writes, even as root.
	if err := os.Remove(journal); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(journal, []byte("unavailable"), 0o600); err != nil {
		t.Fatal(err)
	}
	var blocked atomic.Bool
	blocked.Store(true)
	if err := db.Callback().Create().Before("gorm:create").Register("memory-accounting-outage", func(tx *gorm.DB) {
		if blocked.Load() && tx.Statement.Table == "token_usage_events" {
			tx.AddError(errors.New("database unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	entry := ledgertest.Entry{ID: "memory-operation", Source: "conversation", Usage: &models.TokenUsage{InputTokens: 23}}
	ledgertest.Record(db, entry)
	assertLedgerTotal(t, db, 0, 0)
	blocked.Store(false)
	r.Flush()
	assertLedgerTotal(t, db, 1, 23)
	r.Flush()
	ledgertest.Record(db, entry)
	assertLedgerTotal(t, db, 1, 23)
	if err := os.Remove(journal); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(journal, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := ledgertest.Pending(db); got != 0 {
		t.Fatalf("pending after SQL recovery=%d", got)
	}
}
