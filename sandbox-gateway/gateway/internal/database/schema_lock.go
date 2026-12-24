package database

import (
	"database/sql"
	"fmt"

	"gorm.io/gorm"
)

// Serialize bootstrap across processes, also when a gateway is accidentally
// pointed at the same database. The lock is released on connection failure.
func withSchemaLock(db *gorm.DB, init func(*gorm.DB) error) error {
	switch db.Name() {
	case "postgres":
		return db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('grasp.schema.startup'), hashtext(current_schema()::text))").Error; err != nil {
				return fmt.Errorf("lock PostgreSQL schema: %w", err)
			}
			return init(tx)
		}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	default:
		return fmt.Errorf("postgres is required")
	}
}
