// Package database opens the store and initializes the fresh-install schema.
package database

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/rs/zerolog/log"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/models"
)

// Schema opens databases with the table set assembled by the caller. Its
// SQLite test template is shared by callers using the same Schema.
type Schema struct {
	tables             []any
	afterWorkspace     func(*gorm.DB) error
	sqliteTemplateOnce sync.Once
	sqliteTemplate     []byte
	sqliteTemplateErr  error
}

// NewSchema captures tables in migration order and the seed after the workspace.
func NewSchema(tables []any, afterWorkspace func(*gorm.DB) error) *Schema {
	return &Schema{tables: slices.Clone(tables), afterWorkspace: afterWorkspace}
}

// Open opens the configured database and file store.
func (s *Schema) Open(cfg config.DatabaseConfig) (*gorm.DB, error) {
	return s.openDatabase(cfg, "", filestore.New)
}

// OpenWithFiles validates application directories before adopting an empty database.
func (s *Schema) OpenWithFiles(cfg config.DatabaseConfig, root string, freshDirs ...string) (*gorm.DB, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("file storage root is required")
	}
	return s.openDatabase(cfg, root, filestore.New, freshDirs...)
}

// OpenWithStorage attaches the configured payload backend to the application database.
func (s *Schema) OpenWithStorage(cfg config.DatabaseConfig, storage config.StorageConfig, freshDirs ...string) (*gorm.DB, error) {
	root := filepath.Join(storage.BlobsRoot, "payloads")
	if storage.Driver != config.StorageS3 {
		return s.OpenWithFiles(cfg, root, freshDirs...)
	}
	store, err := filestore.NewFromConfig(storage)
	if err != nil {
		return nil, err
	}
	db, err := s.openDatabase(cfg, root, func(string) (*filestore.Store, error) {
		return store, nil
	}, freshDirs...)
	if err != nil {
		store.Close()
	}
	return db, err
}

func (s *Schema) openDatabase(cfg config.DatabaseConfig, root string, openStore func(string) (*filestore.Store, error), freshDirs ...string) (*gorm.DB, error) {
	var backupPath string
	if cfg.Driver == config.DatabaseDriverUnset || cfg.Driver == config.DatabaseDriverSQLite {
		if info, err := os.Stat(cfg.Path); err == nil && info.Size() > 0 {
			backupPath = cfg.Path
		}
	}
	db, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	if root == "" {
		if db.Name() == string(config.DatabaseDriverSQLite) {
			path := strings.SplitN(cfg.Path, "?", 2)[0]
			if path == ":memory:" || strings.HasPrefix(path, "file:") {
				root, err = os.MkdirTemp("", "grasp-payloads-*")
			} else {
				root = filepath.Join(filepath.Dir(path), "payloads")
			}
		} else {
			root = "data/payloads"
		}
	}
	if err == nil {
		err = withSchemaLock(db, func(tx *gorm.DB) error {
			return s.initializeSchema(tx, append(freshDirs, root))
		})
	}
	if err == nil {
		var store *filestore.Store
		store, err = openStore(root)
		if err == nil {
			err = filestore.AttachStore(db, store)
			if err != nil {
				store.Close()
			}
		}
	}
	if err != nil {
		_ = Close(db)
		return nil, err
	}
	if backupPath != "" {
		backupSQLite(db, backupPath, time.Now())
	}
	return db, nil
}

// OpenExisting is used by deployment commands. It opens a ready installation
// without creating tables or attaching the file store.
func OpenExisting(cfg config.DatabaseConfig) (*gorm.DB, error) {
	if cfg.Driver == config.DatabaseDriverUnset || cfg.Driver == config.DatabaseDriverSQLite {
		path, query, _ := strings.Cut(cfg.Path, "?")
		info, err := os.Stat(strings.TrimPrefix(path, "file:"))
		if err != nil || info.IsDir() {
			return nil, fmt.Errorf("start Grasp before issuing an installation code")
		}
		if query != "" {
			query += "&"
		}
		cfg.Path = "file:" + strings.TrimPrefix(path, "file:") + "?" + query + "mode=rw&_busy_timeout=5000"
	}
	db, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	ready, err := schemaReady(db)
	if err != nil || !ready {
		_ = Close(db)
		return nil, fmt.Errorf("start a Grasp installation with the current database schema first")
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

// OpenSQLite opens a SQLite database and its sibling payload directory.
func (s *Schema) OpenSQLite(path string) (*gorm.DB, error) {
	return s.Open(config.DatabaseConfig{Driver: config.DatabaseDriverSQLite, Path: path})
}

const sqliteBackupKeep = 3

// backupSQLite snapshots an existing installation into <dir>/backup, keeping
// the newest sqliteBackupKeep copies. Failures
// only warn: a broken backup must not block startup.
func backupSQLite(db *gorm.DB, path string, now time.Time) {
	dir := filepath.Join(filepath.Dir(path), "backup")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Warn().Err(err).Str("dir", dir).Msg("sqlite backup skipped")
		return
	}
	tmp, err := os.CreateTemp(dir, ".snapshot-")
	if err != nil {
		log.Warn().Err(err).Msg("sqlite backup skipped")
		return
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err = tmp.Close(); err == nil {
		err = db.Exec("VACUUM INTO ?", tmp.Name()).Error
	}
	dest := filepath.Join(dir, "grasp-"+now.UTC().Format("20060102-150405.000000000")+
		"-"+strings.TrimPrefix(filepath.Base(tmp.Name()), ".snapshot-")+".db")
	if err == nil {
		err = os.Rename(tmp.Name(), dest)
	}
	if err != nil {
		log.Warn().Err(err).Str("dest", dest).Msg("sqlite backup failed")
		return
	}
	log.Info().Str("dest", dest).Msg("sqlite backup written")
	pruneSQLiteBackups(dir, sqliteBackupKeep)
}

func pruneSQLiteBackups(dir string, keep int) {
	matches, err := filepath.Glob(filepath.Join(dir, "grasp-*.db"))
	if err != nil || len(matches) <= keep {
		return
	}
	sort.Strings(matches)
	for _, old := range matches[:len(matches)-keep] {
		if err := os.Remove(old); err != nil {
			log.Warn().Err(err).Str("path", old).Msg("sqlite backup prune failed")
		}
	}
}

// OpenSQLiteTest opens a migrated SQLite DB at path by cloning this Schema's
// cached template. Call Close before cleaning up its storage directory. Unit
// tests that open a fresh DB per case should prefer this
// over OpenSQLite: AutoMigrate of the full model set is multi-second on cold
// disks and routinely pushes engine/handlers packages near the default 10m
// go-test timeout when every case pays that cost.
func (s *Schema) OpenSQLiteTest(path string) (*gorm.DB, error) {
	if err := s.ensureSQLiteTemplate(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, s.sqliteTemplate, 0o644); err != nil {
		return nil, err
	}
	db, err := connect(config.DatabaseConfig{Driver: config.DatabaseDriverSQLite, Path: path})
	if err != nil {
		return nil, err
	}
	if err := filestore.Attach(db, filepath.Join(filepath.Dir(path), "payloads")); err != nil {
		_ = Close(db)
		return nil, err
	}
	return db, nil
}

func (s *Schema) ensureSQLiteTemplate() error {
	s.sqliteTemplateOnce.Do(func() {
		dir, err := os.MkdirTemp("", "grasp-schema-*")
		if err != nil {
			s.sqliteTemplateErr = err
			return
		}
		defer func() { _ = os.RemoveAll(dir) }()
		path := filepath.Join(dir, "template.db")
		// Build the template with DELETE journal so the schema lives in a single
		// file (no -wal/-shm) and a byte-for-byte copy is a complete DB.
		db, err := connect(config.DatabaseConfig{Driver: config.DatabaseDriverSQLite, Path: path + "?_journal_mode=DELETE&_busy_timeout=5000&_foreign_keys=on"})
		if err != nil {
			s.sqliteTemplateErr = err
			return
		}
		if err := s.initializeSchema(db, nil); err != nil {
			s.sqliteTemplateErr = err
			_ = closeGorm(db)
			return
		}
		if err := closeGorm(db); err != nil {
			s.sqliteTemplateErr = err
			return
		}
		s.sqliteTemplate, s.sqliteTemplateErr = os.ReadFile(path)
	})
	return s.sqliteTemplateErr
}

func closeGorm(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

func connect(cfg config.DatabaseConfig) (*gorm.DB, error) {
	options := gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	var dialector gorm.Dialector
	switch cfg.Driver {
	case config.DatabaseDriverUnset, config.DatabaseDriverSQLite:
		dsn := cfg.Path
		if !strings.Contains(dsn, "?") {
			dsn += "?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on"
		}
		dialector = sqlite.Open(dsn)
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
		return nil, fmt.Errorf("unsupported database.driver %q (want sqlite, mysql, or postgres)", cfg.Driver)
	}
	db, err := openWithSQLiteRetry(dialector, options)
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	if db.Name() == string(config.DatabaseDriverSQLite) {
		pool.SetMaxOpenConns(1)
	} else {
		pool.SetMaxOpenConns(20)
		pool.SetMaxIdleConns(10)
		pool.SetConnMaxLifetime(time.Hour)
	}
	return db, nil
}

func openWithSQLiteRetry(dialector gorm.Dialector, gormConfig gorm.Config) (*gorm.DB, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		options := gormConfig
		db, err := gorm.Open(dialector, &options)
		if err == nil {
			return db, nil
		}
		if db != nil {
			_ = closeGorm(db)
		}
		// On a new SQLite file, concurrent opens can conflict while the
		// driver enables WAL, before the schema transaction takes its lock.
		// SQLite may return immediately if waiting would deadlock.
		if dialector.Name() != string(config.DatabaseDriverSQLite) || !sqliteBusy(err) || time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// ensureWorkspace seeds the singleton workspace row.
func ensureWorkspace(db *gorm.DB) error {
	now := time.Now()
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.Workspace{
		ID:        models.WorkspaceID,
		Name:      models.DefaultWorkspaceName,
		CreatedAt: now,
		UpdatedAt: now,
	}).Error
}
