// Package database opens the store and initializes the fresh-install schema.
package database

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/plugins/storage/filestore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Schema opens databases with the table set assembled by the caller. Its
// SQLite test template is shared by callers using the same Schema.
type Schema struct {
	productID          string
	tenantID           func(*gorm.DB) (string, error)
	tables             []any
	seedInstallation   func(*gorm.DB) error
	sqliteTemplateOnce sync.Once
	sqliteTemplate     []byte
	sqliteTemplateErr  error
}

// NewSchema captures table order and the seed hook for a fresh installation.
func NewSchema(productID string, tables []any, seedInstallation func(*gorm.DB) error, tenantID func(*gorm.DB) (string, error)) *Schema {
	return &Schema{productID: productID, tenantID: tenantID, tables: slices.Clone(tables), seedInstallation: seedInstallation}
}

// Open opens the configured database and file store.
func (s *Schema) Open(cfg config.DatabaseConfig) (*gorm.DB, error) {
	return s.openDatabase(cfg, "", nil)
}

// OpenWithFiles validates application directories before adopting an empty database.
func (s *Schema) OpenWithFiles(cfg config.DatabaseConfig, root string, freshDirs ...string) (*gorm.DB, error) {
	return s.OpenWithVolumes(cfg, root, nil, freshDirs...)
}

// Volumes owns marker publication and recovery while the schema lock is held.
// Bind returns a compensating action for links it created, including on error.
// The opener must recheck the installation under a new lock before invoking it.
type Volumes interface {
	RecoverMarker(path, id string) error
	Bind(id string, existing bool) (rollback func() error, err error)
}

// OpenWithVolumes checks volume ownership before attaching the payload store.
// Only a pending installation may create missing markers.
func (s *Schema) OpenWithVolumes(cfg config.DatabaseConfig, root string, volumes Volumes, freshDirs ...string) (*gorm.DB, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("file storage root is required")
	}
	return s.openDatabase(cfg, root, volumes, freshDirs...)
}

func (s *Schema) openDatabase(cfg config.DatabaseConfig, root string, volumes Volumes, freshDirs ...string) (*gorm.DB, error) {
	backupPath := sqliteBackupPath(cfg)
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
		err = s.prepareInstallation(db, cfg.TenantID, append(freshDirs, root), volumes)
	}
	if err == nil {
		err = s.bind(db, cfg.TenantID)
	}
	if err == nil {
		err = filestore.Attach(db, root)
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
func (s *Schema) OpenExisting(cfg config.DatabaseConfig) (*gorm.DB, error) {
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
	ready, err := s.schemaReady(db)
	if err != nil || !ready {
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

// OpenSQLite opens a SQLite database and its sibling payload directory.
func (s *Schema) OpenSQLite(path string) (*gorm.DB, error) {
	return s.Open(config.DatabaseConfig{Driver: config.DatabaseDriverSQLite, Path: path})
}

const sqliteBackupKeep = 3

// Check for a pre-existing database before SQLite can create the file.
func sqliteBackupPath(cfg config.DatabaseConfig) string {
	if cfg.Driver != config.DatabaseDriverUnset && cfg.Driver != config.DatabaseDriverSQLite {
		return ""
	}
	path, query, _ := strings.Cut(cfg.Path, "?")
	if file, ok := strings.CutPrefix(path, "file:"); ok {
		const sqliteMemoryMode = "memory"
		args, _ := url.ParseQuery(query)
		if args.Get("mode") == sqliteMemoryMode {
			return ""
		}
		var err error
		path, err = url.PathUnescape(file)
		if err != nil {
			return ""
		}
	}
	if path == "" || path == ":memory:" {
		return ""
	}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		return path
	}
	return ""
}

// Keep independent retention windows for installations sharing a parent
// directory, including a restored copy opened under another filename.
func backupSQLite(db *gorm.DB, path string, now time.Time) {
	id := TenantID(db)
	if id == "" {
		log.Warn().Msg("sqlite backup skipped without an installation identity")
		return
	}
	owner := fingerprint(id + "\x00" + filepath.Base(path))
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
		"-"+owner+"-"+strings.TrimPrefix(filepath.Base(tmp.Name()), ".snapshot-")+".db")
	if err == nil {
		err = os.Rename(tmp.Name(), dest)
	}
	if err != nil {
		log.Warn().Err(err).Str("dest", dest).Msg("sqlite backup failed")
		return
	}
	log.Info().Str("dest", dest).Msg("sqlite backup written")
	pruneSQLiteBackups(dir, owner)
}

var sqliteBackupName = regexp.MustCompile(`^grasp-[0-9]{8}-[0-9]{6}\.[0-9]{9}-([a-f0-9]{64})-[0-9]+\.db$`)

func pruneSQLiteBackups(dir, owner string) {
	// ReadDir sorts by filename. Leave legacy and unrecognized snapshots
	// untouched because their ownership cannot be established by name.
	files, err := os.ReadDir(dir)
	if err != nil {
		log.Warn().Err(err).Str("dir", dir).Msg("sqlite backup listing failed")
		return
	}
	kept := 0
	for _, file := range slices.Backward(files) {
		match := sqliteBackupName.FindStringSubmatch(file.Name())
		if match == nil || match[1] != owner || !file.Type().IsRegular() {
			continue
		}
		kept++
		if kept <= sqliteBackupKeep {
			continue
		}
		old := filepath.Join(dir, file.Name())
		if err := os.Remove(old); err != nil {
			log.Warn().Err(err).Str("path", old).Msg("sqlite backup prune failed")
		}
	}
}

// OpenSQLiteTest opens an initialized SQLite DB at path by cloning this Schema's
// cached template. Call Close before cleaning up its storage directory. Unit
// tests that open a fresh DB per case should prefer this
// over OpenSQLite. Creating the full schema can take seconds on cold
// disks and routinely pushes engine/handlers packages near the default 10m
// go-test timeout when every case pays that cost.
func (s *Schema) OpenSQLiteTest(path string) (*gorm.DB, error) {
	if _, err := os.Stat(path); err == nil {
		return s.OpenSQLite(path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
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
	if err := s.bind(db, ""); err != nil {
		_ = Close(db)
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
	if cfg.MaxOpenConns < 0 {
		return nil, errors.New("invalid database.max_open_conns")
	}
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
		limit := cfg.MaxOpenConns
		if limit == 0 {
			limit = config.DefaultMaxOpenConns
		}
		pool.SetMaxOpenConns(limit)
		pool.SetMaxIdleConns(min(limit, 10))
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

// Commit the pending installation and its identity before publishing any file.
// A crash or an ambiguous commit can then be reconciled under the same lock on
// restart, even on drivers that roll back DDL. Another opener may finish first.
func (s *Schema) prepareInstallation(db *gorm.DB, tenantID string, dirs []string, volumes Volumes) error {
	var pending string
	err := withSchemaLock(db, func(tx *gorm.DB) error {
		ready, err := s.schemaReady(tx)
		if err != nil {
			return err
		}
		if ready {
			if volumes == nil {
				return nil
			}
			id, err := s.installationID(tx, tenantID)
			if err != nil {
				return err
			}
			_, err = volumes.Bind(id, true)
			return err
		}
		if tenantID != "" {
			return errors.New("a pinned tenant requires an existing database")
		}
		if err := s.initializeWithVolumes(tx, dirs, volumes); err != nil || volumes == nil {
			return err
		}
		pending, err = s.installationID(tx, "")
		return err
	})
	if err != nil || pending == "" {
		return err
	}
	return s.publishVolumes(db, pending, dirs, volumes)
}

func (s *Schema) publishVolumes(db *gorm.DB, pending string, dirs []string, volumes Volumes) error {
	var rollback func() error
	finish := func(tx *gorm.DB) error {
		var err error
		rollback, err = s.finishInstallation(tx, pending, dirs, volumes)
		return err
	}
	err := withSchemaLock(db, func(tx *gorm.DB) error {
		// The MySQL schema lock is connection scoped so DDL can commit.
		// Only the final update needs a transaction around publication.
		if tx.Name() == string(config.DatabaseDriverMySQL) {
			return tx.Transaction(finish)
		}
		return finish(tx)
	})
	if err == nil || rollback == nil {
		return err
	}
	// Disconnects release the schema lock. A peer may already have adopted
	// our links, or the server may have committed despite a lost reply.
	recheck := withSchemaLock(db, func(tx *gorm.DB) error {
		state, err := s.installationState(tx, pending)
		if err != nil || state.Complete {
			return err
		}
		return rollback()
	})
	return errors.Join(err, recheck)
}
