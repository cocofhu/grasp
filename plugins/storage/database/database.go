// Package database opens the store and initializes the fresh-install schema.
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
	productID          string
	dataAliases        []string
	previousProductIDs []string
	tenantID           func(*gorm.DB) (string, error)
	tables             []any
	seedInstallation   func(*gorm.DB) error
}

// NewSchema captures table order and the seed hook for a fresh installation.
func NewSchema(productID string, tables []any, seedInstallation func(*gorm.DB) error, tenantID func(*gorm.DB) (string, error)) *Schema {
	return &Schema{productID: productID, tenantID: tenantID, tables: slices.Clone(tables), seedInstallation: seedInstallation}
}

// WithDataAliases accepts completed installations with equivalent historical
// IDs. Opening or upgrading them preserves the original ID.
func (s Schema) WithDataAliases(ids []string) *Schema {
	s.dataAliases = slices.Clone(ids)
	return &s
}

func (s *Schema) sameDataContract(state bootstrap) bool {
	return state.ProductID == s.productID || state.Complete && slices.Contains(s.dataAliases, state.ProductID)
}

// WithPreviousProduct allows a predecessor to coexist during a rollout.
// The explicit upgrade still advances its ID.
func (s Schema) WithPreviousProduct(id string) *Schema {
	s.previousProductIDs = slices.Concat(s.previousProductIDs, []string{id})
	return &s
}

func (s *Schema) previousProduct(id string) bool {
	return len(id) == 64 && slices.Contains(s.previousProductIDs, id)
}

// Open initializes only the relational schema for tooling and tests.
func (s *Schema) Open(cfg config.DatabaseConfig) (*gorm.DB, error) {
	return s.OpenWithNamespace(cfg, nil)
}

// BindNamespace verifies an existing installation or claims a pending one.
type BindNamespace func(id string, existing bool) error

// OpenWithNamespace commits the installation ID before object publication.
func (s *Schema) OpenWithNamespace(cfg config.DatabaseConfig, bind BindNamespace) (*gorm.DB, error) {
	db, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	err = s.prepareInstallation(db, cfg.TenantID, bind)
	if err == nil {
		err = s.bind(db, cfg.TenantID)
	}
	if err != nil {
		_ = Close(db)
		return nil, err
	}
	return db, nil
}

// OpenExisting is used by deployment commands. It opens a ready installation
// without creating tables or attaching the file store.
func (s *Schema) OpenExisting(cfg config.DatabaseConfig) (*gorm.DB, error) {
	db, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	ready, err := s.schemaReady(db)
	if err != nil {
		_ = Close(db)
		return nil, err
	}
	if !ready {
		_ = Close(db)
		return nil, fmt.Errorf("start a Grasp installation with the current database schema first")
	}
	if err := s.bind(db, cfg.TenantID); err != nil {
		_ = Close(db)
		return nil, err
	}
	return db, nil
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

// Commit the pending installation and its identity before publishing any file.
// A crash or an ambiguous commit can then be reconciled under the same lock on
// restart, even on drivers that roll back DDL. Another opener may finish first.
func (s *Schema) prepareInstallation(db *gorm.DB, tenantID string, bind BindNamespace) error {
	var pending string
	err := withSchemaLock(db, func(tx *gorm.DB) error {
		ready, err := s.schemaReady(tx)
		if err != nil {
			return err
		}
		if ready {
			if bind == nil {
				return nil
			}
			id, err := s.installationID(tx, tenantID)
			if err != nil {
				return err
			}
			return bind(id, true)
		}
		if tenantID != "" {
			return errors.New("a pinned tenant requires an existing database")
		}
		if err := s.initializeSchema(tx, bind != nil); err != nil || bind == nil {
			return err
		}
		pending, err = s.installationID(tx, "")
		return err
	})
	if err != nil || pending == "" {
		return err
	}
	// Keep the same pending ID after a timeout or ambiguous commit. Never
	// compensate by deleting a marker another controller may already use.
	return withSchemaLock(db, func(tx *gorm.DB) error {
		state, err := s.installationState(tx, pending)
		if err != nil {
			return err
		}
		if err := bind(pending, state.Complete); err != nil {
			return err
		}
		if state.Complete {
			return nil
		}
		return markComplete(tx, state)
	})
}
