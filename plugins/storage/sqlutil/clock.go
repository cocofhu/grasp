package sqlutil

import (
	"gorm.io/gorm"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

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
