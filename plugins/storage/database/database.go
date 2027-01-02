// Package database opens the store and migrates the selected plugins.
package database

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/plugins/storage/filestore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Schema opens databases with the table set assembled by the caller.
type Schema struct {
	tables []any
	seed   func(*gorm.DB) error
}

// NewSchema captures table order and the idempotent seed hook.
func NewSchema(tables []any, seed func(*gorm.DB) error) *Schema {
	return &Schema{tables: slices.Clone(tables), seed: seed}
}

// Open migrates the selected plugins before any worker can use the pool.
func (s *Schema) Open(cfg config.DatabaseConfig) (*gorm.DB, error) {
	db, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	if err := withSchemaLock(db, s.migrate); err != nil {
		return nil, errors.Join(err, Close(db))
	}
	return db, nil
}

func (s *Schema) migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(s.tables...); err != nil {
		return err
	}
	return s.seed(db)
}

// OpenExisting lets setup-code and rotate-secrets use an existing database
// without creating tables or writing initial data.
func (s *Schema) OpenExisting(cfg config.DatabaseConfig) (*gorm.DB, error) {
	return connect(cfg)
}

// Close fences file publications before releasing the database. Background
// jobs may still settle after admission stops; they must not recreate storage
// directories after the caller has closed and removed the database workspace.
func Close(db *gorm.DB) error {
	if store, err := filestore.FromDB(db); err == nil {
		store.Close()
	}
	conn, err := db.DB()
	if err != nil {
		return err
	}
	return conn.Close()
}

func closeGorm(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

func connect(cfg config.DatabaseConfig) (*gorm.DB, error) {
	if cfg.MaxOpenConns < 0 {
		return nil, errors.New("invalid database.max_open_conns")
	}
	if cfg.Connector != nil {
		return cfg.Connector.Open()
	}
	options := gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	var dialector gorm.Dialector
	switch cfg.Driver {
	case config.DatabaseDriverMySQL:
		if strings.TrimSpace(cfg.DSN) == "" {
			return nil, fmt.Errorf("mysql driver selected but database.dsn is empty")
		}
		dialector = mysql.Open(cfg.DSN)
	case config.DatabaseDriverPostgres:
		dsn := strings.TrimSpace(cfg.DSN)
		if dsn == "" {
			return nil, fmt.Errorf("postgres driver selected but database.dsn is empty")
		}
		conn, err := pgx.ParseConfig(dsn)
		if err != nil {
			return nil, fmt.Errorf("invalid PostgreSQL database.dsn")
		}
		dialector = postgres.New(postgres.Config{Conn: stdlib.OpenDB(*conn)})
		// Use the precision PostgreSQL can round-trip for persisted timestamps.
		options.NowFunc = func() time.Time { return time.Now().Truncate(time.Microsecond) }
	default:
		return nil, fmt.Errorf("unsupported database.driver %q (want postgres or mysql)", cfg.Driver)
	}
	db, err := gorm.Open(dialector, &options)
	if err != nil {
		if db != nil {
			_ = closeGorm(db)
		}
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	limit := cfg.MaxOpenConns
	if limit == 0 {
		limit = config.DefaultMaxOpenConns
	}
	pool.SetMaxOpenConns(limit)
	pool.SetMaxIdleConns(min(limit, 10))
	pool.SetConnMaxLifetime(time.Hour)
	return db, nil
}
