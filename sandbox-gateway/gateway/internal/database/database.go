package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"sandbox-gateway/internal/config"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/rs/zerolog/log"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// queryLogger reports failures and slow queries without rendering arguments,
// journal bodies or PostgreSQL error details that may contain row contents.
type queryLogger struct{ logger.Interface }

func (queryLogger) Trace(_ context.Context, start time.Time, _ func() (string, int64), err error) {
	elapsed := time.Since(start)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		event := log.Error().Dur("duration", elapsed).Str("type", fmt.Sprintf("%T", err))
		var pg interface{ SQLState() string }
		if errors.As(err, &pg) {
			event.Str("sqlstate", pg.SQLState())
		}
		event.Msg("gateway database query failed")
	} else if elapsed >= time.Second {
		log.Warn().Dur("duration", elapsed).Msg("slow gateway database query")
	}
}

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
		Logger: queryLogger{logger.Default.LogMode(logger.Warn)},
	})
	if err != nil {
		closeDB(db)
		return nil, fmt.Errorf("open %s: %w", dialector.Name(), err)
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	// At most 24 long-lived coordination transactions per replica. Keep
	// additional capacity for journal reads and completed lifecycle writes.
	pool.SetMaxOpenConns(32)
	pool.SetMaxIdleConns(8)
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
		if conn.ConnectTimeout == 0 {
			conn.ConnectTimeout = 5 * time.Second
		}
		return postgres.New(postgres.Config{Conn: stdlib.OpenDB(*conn)}), nil
	default:
		return nil, fmt.Errorf("unsupported database.driver %q (want postgres)", cfg.Driver)
	}
}
