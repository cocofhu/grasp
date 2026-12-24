package databasetest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

const SQLiteDriver = sqlutil.SQLiteDialect

// Config supplies a local fixture only to tests that select the embedded dialect.
func Config(driver config.DatabaseDriver, path string) config.DatabaseConfig {
	if string(driver) == SQLiteDriver {
		return SQLite(path)
	}
	return config.DatabaseConfig{Driver: driver}
}

func SQLite(path string) config.DatabaseConfig {
	return config.DatabaseConfig{Connector: sqliteFile(path)}
}

type sqliteFile string

func (file sqliteFile) Open() (*gorm.DB, error) {
	dsn := string(file)
	if !strings.Contains(dsn, "?") {
		dsn += "?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on"
	}
	// Concurrent openers can conflict while enabling WAL on a new test file.
	deadline := time.Now().Add(5 * time.Second)
	for {
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err == nil {
			pool, err := db.DB()
			if err != nil {
				return nil, err
			}
			pool.SetMaxOpenConns(1)
			return db, nil
		}
		if db != nil {
			if pool, poolErr := db.DB(); poolErr == nil {
				_ = pool.Close()
			}
		}
		if !sqliteBusy(err) || time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

var template = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "grasp-schema-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "template.db")
	// Keep the entire schema in a single file, without a WAL sidecar.
	db, err := migratedSchema.Open(SQLite(path + "?_journal_mode=DELETE&_busy_timeout=5000&_foreign_keys=on"))
	if err != nil {
		return nil, err
	}
	if err := database.Close(db); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// OpenClone copies the initialized test schema without attaching a file store.
func OpenClone(path string) (*gorm.DB, error) {
	if _, err := os.Stat(path); err == nil {
		return migratedSchema.Open(SQLite(path))
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	data, err := template()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	return migratedSchema.OpenExisting(SQLite(path))
}
