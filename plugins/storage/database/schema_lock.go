package database

import (
	"database/sql"
	"fmt"

	"gorm.io/gorm"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Serialize bootstrap across processes, also when a gateway is accidentally
// pointed at the same database. The lock is released on connection failure.
func withSchemaLock(db *gorm.DB, init func(*gorm.DB) error) error {
	switch db.Name() {
	case string(config.DatabaseDriverPostgres):
		return db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('grasp.schema.startup'), hashtext(current_schema()::text))").Error; err != nil {
				return fmt.Errorf("lock PostgreSQL schema: %w", err)
			}
			return init(tx)
		}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	case string(config.DatabaseDriverMySQL):
		const lockName = "CONCAT('grasp.schema.', LEFT(SHA2(DATABASE(), 256), 48))"
		return db.Connection(func(conn *gorm.DB) error {
			conn = conn.Session(&gorm.Session{NewDB: true})
			var acquired sql.NullInt64
			if err := conn.Raw("SELECT GET_LOCK(" + lockName + ", 30)").Scan(&acquired).Error; err != nil {
				return fmt.Errorf("lock MySQL schema: %w", err)
			}
			if acquired.Int64 != 1 {
				return fmt.Errorf("could not acquire MySQL schema lock")
			}
			defer func() { _ = conn.Exec("DO RELEASE_LOCK(" + lockName + ")").Error }()
			return init(conn)
		})
	default:
		return db.Connection(func(conn *gorm.DB) error {
			conn = conn.Session(&gorm.Session{NewDB: true})
			if err := conn.Exec("PRAGMA busy_timeout = 5000").Error; err != nil {
				return err
			}
			if err := conn.Exec("BEGIN IMMEDIATE").Error; err != nil {
				return fmt.Errorf("lock SQLite schema: %w", err)
			}
			committed := false
			defer func() {
				if !committed {
					_ = conn.Exec("ROLLBACK").Error
				}
			}()
			if err := init(conn.Session(&gorm.Session{SkipDefaultTransaction: true})); err != nil {
				return err
			}
			err := conn.Exec("COMMIT").Error
			committed = err == nil
			return err
		})
	}
}
