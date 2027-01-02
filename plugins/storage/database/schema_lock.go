package database

import (
	"database/sql"
	"errors"
	"fmt"

	"gorm.io/gorm"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Serialize plugin migrations on a single connection across replicas.
func withSchemaLock(db *gorm.DB, migrate func(*gorm.DB) error) error {
	switch db.Name() {
	case string(config.DatabaseDriverPostgres):
		return db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('grasp.schema.startup'), hashtext(current_schema()::text))").Error; err != nil {
				return fmt.Errorf("lock PostgreSQL schema: %w", err)
			}
			return migrate(tx)
		}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	case string(config.DatabaseDriverMySQL):
		const lockName = "CONCAT('grasp.schema.', LEFT(SHA2(DATABASE(), 256), 48))"
		return db.Connection(func(conn *gorm.DB) (err error) {
			conn = conn.Session(&gorm.Session{NewDB: true})
			var acquired sql.NullInt64
			if err := conn.Raw("SELECT GET_LOCK(" + lockName + ", 30)").Scan(&acquired).Error; err != nil {
				return fmt.Errorf("lock MySQL schema: %w", err)
			}
			if acquired.Int64 != 1 {
				return fmt.Errorf("could not acquire MySQL schema lock")
			}
			defer func() {
				err = errors.Join(err, conn.Exec("DO RELEASE_LOCK("+lockName+")").Error)
			}()
			return migrate(conn)
		})
	default:
		return fmt.Errorf("unsupported database driver %q", db.Name())
	}
}
