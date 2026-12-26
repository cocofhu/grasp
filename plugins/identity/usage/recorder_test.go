package tokenledger_test

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
	"github.com/cocofhu/grasp/plugins/identity/usage/internal/app"
	"github.com/cocofhu/grasp/plugins/identity/usage/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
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
	r, err := app.Start(db, databasetest.Bucket(journal))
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
	app.Record(db, usageinput.Report{ID: "actual-turn", Source: "conversation", Usage: &tokens.TokenUsage{InputTokens: 20, CacheReadTokens: 30}})
	app.Record(db, usageinput.Report{ID: "actual-turn", Source: "conversation", Partial: true, Usage: &tokens.TokenUsage{InputTokens: 10}})
	if got := app.Pending(db); got != 2 {
		t.Fatalf("pending=%d want 2", got)
	}
	var receipts int64
	if err := db.Model(&store.TokenUsageReport{}).Count(&receipts).Error; err != nil || receipts != 0 {
		t.Fatalf("failed transaction kept receipt: %d err=%v", receipts, err)
	}
	files, err := filepath.Glob(filepath.Join(journal, "reports", "*.json"))
	if err != nil || len(files) != 2 {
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
	r2, err := app.Start(db2, databasetest.Bucket(journal))
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	assertLedgerTotal(t, db2, 1, 50)
	if got := app.Pending(db2); got != 0 {
		t.Fatalf("pending after restart=%d", got)
	}
	// Simulate a successful SQL commit followed by a crash before unlink.
	if err := os.MkdirAll(filepath.Dir(files[0]), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(files[0], raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r2.Flush()
	app.Record(db2, usageinput.Report{ID: "actual-turn", Source: "conversation", Usage: &tokens.TokenUsage{InputTokens: 20, CacheReadTokens: 30}})
	assertLedgerTotal(t, db2, 1, 50)
	if got := app.Pending(db2); got != 0 {
		t.Fatalf("pending after replay=%d", got)
	}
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
	entry := usageinput.Report{ID: "one-op", Source: "conversation", Partial: true}
	app.Record(db, entry)
	assertLedgerTotal(t, db, 0, 0)
	entry.Usage = &tokens.TokenUsage{InputTokens: 10}
	app.Record(db, entry)
	assertLedgerTotal(t, db, 1, 10)
	entry.Partial = false
	entry.Usage = &tokens.TokenUsage{InputTokens: 30, OutputTokens: 7}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { app.Record(db, entry) })
	}
	wg.Wait()
	assertLedgerTotal(t, db, 1, 37)
	// A stale provisional report must never overwrite the completed one.
	app.Record(db, usageinput.Report{ID: "one-op", Source: "conversation", Partial: true, Usage: &tokens.TokenUsage{InputTokens: 10}})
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
	entry := usageinput.Report{ID: "same-operation", Source: "conversation", Usage: &tokens.TokenUsage{InputTokens: 12}}
	app.Record(db, entry)
	app.Record(db, entry)
	assertLedgerTotal(t, db, 1, 12)
}

func TestRecorderRetriesMemoryReportsWhenOnlySQLRecovers(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "memory-recovery.db"))
	if err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(t.TempDir(), "journal")
	r, err := app.Start(db, databasetest.Bucket(journal))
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
	entry := usageinput.Report{ID: "memory-operation", Source: "conversation", Usage: &tokens.TokenUsage{InputTokens: 23}}
	app.Record(db, entry)
	assertLedgerTotal(t, db, 0, 0)
	blocked.Store(false)
	r.Flush()
	assertLedgerTotal(t, db, 1, 23)
	r.Flush()
	app.Record(db, entry)
	assertLedgerTotal(t, db, 1, 23)
	if err := os.Remove(journal); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(journal, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := app.Pending(db); got != 0 {
		t.Fatalf("pending after SQL recovery=%d", got)
	}
}

func TestMemoryRetryKeepsPeerFinalReport(t *testing.T) {
	journal := filepath.Join(t.TempDir(), "journal")
	blocked := true
	open := func() (*gorm.DB, *app.Recorder) {
		t.Helper()
		db := databasetest.TemporarySQLite(t)
		recorder, err := app.Start(db, databasetest.Bucket(journal))
		if err != nil {
			t.Fatal(err)
		}
		recorder.Close() // Drive both retry loops deterministically with Flush.
		if err := db.Callback().Create().Before("gorm:create").Register("unavailable-usage", func(tx *gorm.DB) {
			if blocked && tx.Statement.Table == "token_usage_events" {
				tx.AddError(errors.New("offline"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		return db, recorder
	}
	first, a := open()
	second, _ := open()
	if err := os.WriteFile(filepath.Join(journal, "reports"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	app.Record(first, usageinput.Report{ID: "overlap", Source: "conversation", Partial: true, Usage: &tokens.TokenUsage{InputTokens: 5}})
	if err := os.Remove(filepath.Join(journal, "reports")); err != nil {
		t.Fatal(err)
	}
	app.Record(second, usageinput.Report{ID: "overlap", Source: "conversation", Usage: &tokens.TokenUsage{InputTokens: 31}})
	blocked = false
	a.Flush()
	assertLedgerTotal(t, first, 1, 31)
}
