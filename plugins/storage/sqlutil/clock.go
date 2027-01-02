package sqlutil

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// ClockMillis returns a dialect-specific SQL expression in Unix milliseconds.
// Lease decisions use the clock on the primary. In particular, PostgreSQL
// CURRENT_TIMESTAMP is fixed at transaction start, before any lock waits.
func ClockMillis(tx *gorm.DB) string {
	if tx.Name() == string(config.DatabaseDriverMySQL) {
		return "CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3)) * 1000 AS SIGNED)"
	}
	return "CAST(EXTRACT(EPOCH FROM clock_timestamp()) * 1000 AS BIGINT)"
}

// WallTime supplies the same time source for completion and baseline writes.
func WallTime(db *gorm.DB) clause.Expr {
	if db.Name() == string(config.DatabaseDriverMySQL) {
		return gorm.Expr("UTC_TIMESTAMP(3)")
	}
	return gorm.Expr("clock_timestamp()")
}
