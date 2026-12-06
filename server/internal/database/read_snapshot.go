package database

import (
	"context"
	"database/sql"
	"net/url"

	"github.com/cocofhu/grasp/internal/filestore"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// ReadSnapshot holds a consistent SQL snapshot for an export without holding
// Grasp's single SQLite writer connection for the duration of ZIP generation.
func ReadSnapshot(ctx context.Context, db *gorm.DB, read func(*gorm.DB) error) error {
	options := &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead}
	if db.Name() != "sqlite" {
		return db.WithContext(ctx).Transaction(read, options)
	}
	var mode string
	if err := db.WithContext(ctx).Raw("PRAGMA journal_mode").Scan(&mode).Error; err != nil {
		return err
	}
	if mode != "wal" {
		// In-memory and rollback-journal databases cannot run a long read
		// transaction alongside writers. The export uses bounded cutoff pages.
		return read(db.WithContext(ctx))
	}
	var locations []struct{ Name, File string }
	if err := db.WithContext(ctx).Raw("PRAGMA database_list").Scan(&locations).Error; err != nil {
		return err
	}
	for _, location := range locations {
		if location.Name != "main" || location.File == "" {
			continue
		}
		dsn := url.URL{Scheme: "file", Path: location.File, RawQuery: "mode=ro&_query_only=1&_busy_timeout=5000"}
		pool, err := sql.Open(sqlite.DriverName, dsn.String())
		if err != nil {
			return err
		}
		defer func() { _ = pool.Close() }()
		pool.SetMaxOpenConns(1)
		reader, err := gorm.Open(sqlite.New(sqlite.Config{Conn: pool}), &gorm.Config{Logger: db.Logger, DisableAutomaticPing: true})
		if err != nil {
			return err
		}
		return reader.WithContext(filestore.WithReadStore(ctx, db)).Transaction(read, options)
	}
	return read(db.WithContext(ctx))
}
