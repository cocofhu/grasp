package sqlutil

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// SQLiteDialect identifies the in-process fixture used by unit tests.
// It is not a deployment driver.
const SQLiteDialect = "sqlite"

// ClockMillis returns a dialect-specific SQL expression in Unix milliseconds.
// Lease decisions use the clock on the primary. In particular, PostgreSQL
// CURRENT_TIMESTAMP is fixed at transaction start, before any lock waits.
func ClockMillis(tx *gorm.DB) string {
	switch tx.Name() {
	case string(config.DatabaseDriverPostgres):
		return "CAST(EXTRACT(EPOCH FROM clock_timestamp()) * 1000 AS BIGINT)"
	case string(config.DatabaseDriverMySQL):
		return "CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3)) * 1000 AS SIGNED)"
	default:
		return "CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)"
	}
}

// WallTime supplies the same time source for completion and baseline writes.
// Server databases own the clock across controllers. Embedded SQLite uses the
// local process clock to retain nanosecond precision between adjacent writes.
func WallTime(db *gorm.DB) clause.Expr {
	switch db.Name() {
	case string(config.DatabaseDriverPostgres):
		return gorm.Expr("clock_timestamp()")
	case string(config.DatabaseDriverMySQL):
		return gorm.Expr("UTC_TIMESTAMP(3)")
	default:
		return gorm.Expr("?", time.Now().UTC())
	}
}
