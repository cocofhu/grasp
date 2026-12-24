package database

import (
	"fmt"
	"strings"

	"sandbox-gateway/internal/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Open opens the configured database and initializes the gateway schema.
func Open(cfg config.DBConfig) (*gorm.DB, error) {
	dialector, err := dialectorFor(cfg)
	if err != nil {
		return nil, err
	}
	return OpenWithDialector(dialector)
}

// OpenWithDialector initializes the schema on an explicitly supplied backend.
func OpenWithDialector(dialector gorm.Dialector) (*gorm.DB, error) {
	db, err := gorm.Open(dialector, &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		closeDB(db)
		return nil, fmt.Errorf("open %s: %w", dialector.Name(), err)
	}
	err = withSchemaLock(db, func(tx *gorm.DB) error {
		return initializeSchema(tx)
	})
	if err != nil {
		closeDB(db)
		return nil, fmt.Errorf("initialize gateway database: %w", err)
	}
	return db, nil
}

func closeDB(db *gorm.DB) {
	if db != nil {
		if pool, err := db.DB(); err == nil {
			_ = pool.Close()
		}
	}
}

func dialectorFor(cfg config.DBConfig) (gorm.Dialector, error) {
	driver := strings.ToLower(strings.TrimSpace(cfg.Driver))
	switch driver {
	case "postgres":
		dsn := strings.TrimSpace(cfg.DSN)
		if dsn == "" {
			return nil, fmt.Errorf("postgres requires database.dsn")
		}
		conn, err := pgx.ParseConfig(dsn)
		if err != nil {
			// Malformed DSNs can contain credentials in the parse error.
			return nil, fmt.Errorf("invalid PostgreSQL database.dsn")
		}
		return postgres.New(postgres.Config{Conn: stdlib.OpenDB(*conn)}), nil
	default:
		return nil, fmt.Errorf("unsupported database.driver %q (want postgres)", cfg.Driver)
	}
}
