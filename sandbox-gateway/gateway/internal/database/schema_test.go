package database

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/models"

	"gorm.io/gorm"
)

func TestSQLiteRejectsSchemaDriftWithoutChangingSandboxOrIdentity(t *testing.T) {
	cfg := config.DBConfig{Path: filepath.Join(t.TempDir(), "gateway.db")}
	db, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB(db)
	id, err := InstallationID(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Sandbox{ID: "fixture", Status: models.StatusRunning}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE sandboxes DROP COLUMN namespace").Error; err != nil {
		t.Fatal(err)
	}
	if reopened, err := Open(cfg); err == nil || reopened != nil {
		t.Fatal("adopted a divergent gateway database")
	}
	if db.Migrator().HasColumn(&models.Sandbox{}, "namespace") {
		t.Fatal("reopen modified the sandbox table")
	}
	var row models.Sandbox
	if err := db.Take(&row, "id = ?", "fixture").Error; err != nil || row.Status != models.StatusRunning {
		t.Fatalf("reopen changed the existing sandbox: %v", err)
	}
	if got, err := InstallationID(db); err != nil || got != id {
		t.Fatalf("reopen changed the Gateway installation ID: %v", err)
	}
}

func TestInstallationIdentityPersistsAndSeparatesDatabases(t *testing.T) {
	dir := t.TempDir()
	getIdentity := func(name string) string {
		t.Helper()
		db, err := Open(config.DBConfig{Path: filepath.Join(dir, name)})
		if err != nil {
			t.Fatal(err)
		}
		defer closeDB(db)
		id, err := InstallationID(db)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := getIdentity("first.db")
	if first != getIdentity("first.db") || first == getIdentity("second.db") {
		t.Fatal("reopen changed the installation identity or two databases share one identity")
	}
}

func TestSQLiteFreshSchemaSerializesStartup(t *testing.T) {
	cfg := config.DBConfig{Driver: "sqlite", Path: filepath.Join(t.TempDir(), "gateway.db")}
	var opens sync.WaitGroup
	for range 2 {
		opens.Go(func() {
			db, err := Open(cfg)
			if err != nil {
				t.Error(err)
				return
			}
			defer closeDB(db)
			var rows int64
			if err := db.Model(&models.Sandbox{}).Count(&rows).Error; err != nil {
				t.Error(err)
			}
		})
	}
	opens.Wait()
}

func TestStartupResumesIncompleteInstallation(t *testing.T) {
	cfg := config.DBConfig{Path: filepath.Join(t.TempDir(), "gateway.db")}
	dialector, err := dialectorFor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(dialector)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().CreateTable(&bootstrap{}); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallationID(db); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("partial bootstrap had an identity: %v", err)
	}
	closeDB(db)

	reopened, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB(reopened)
	var baseline bootstrap
	if err := reopened.First(&baseline, 1).Error; err != nil {
		t.Fatal(err)
	}
	if !reopened.Migrator().HasTable(&models.Sandbox{}) {
		t.Fatal("sandbox table missing after resuming bootstrap")
	}
	if err := reopened.Model(&baseline).UpdateColumn("installation_id", "invalid").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := InstallationID(reopened); err == nil {
		t.Fatal("accepted an invalid installation identity")
	}
}

func TestSQLiteRollsBackBootstrapWhenSandboxSchemaFails(t *testing.T) {
	dialector, err := dialectorFor(config.DBConfig{Path: filepath.Join(t.TempDir(), "gateway.db")})
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(dialector)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB(db)
	err = withSchemaLock(db, func(tx *gorm.DB) error {
		// A view occupying a managed name must prevent bootstrap.
		if err := tx.Exec("CREATE VIEW sandboxes AS SELECT 1").Error; err != nil {
			return err
		}
		return initializeSchema(tx, nil)
	})
	if err == nil || !strings.Contains(err.Error(), "sandboxes") {
		t.Fatalf("expected sandbox schema creation to fail, got %v", err)
	}
	if db.Migrator().HasTable(&bootstrap{}) {
		t.Fatal("failed SQLite bootstrap left a baseline table")
	}
}

func TestStartupLeavesPreviousSchemaAndE2BStateIntact(t *testing.T) {
	dir := t.TempDir()
	cfg := config.DBConfig{Path: filepath.Join(dir, "gateway.db")}
	dialector, err := dialectorFor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(dialector)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB(db)
	state := filepath.Join(dir, "e2b")
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	previousState := filepath.Join(state, "existing.json")
	if err := os.WriteFile(previousState, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(cfg, state); err == nil || !strings.Contains(err.Error(), "empty E2B state directory") {
		t.Fatalf("unexpected result for a directory with previous state: %v", err)
	}
	if _, err := Open(cfg, previousState); err == nil {
		t.Fatal("bootstrap accepted a file as an E2B state directory")
	}
	if db.Migrator().HasTable(&bootstrap{}) {
		t.Fatal("schema marker created before validating state")
	}
	if err := db.Exec("CREATE TABLE previous (id INT PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := Open(cfg); err == nil || !strings.Contains(err.Error(), "empty sandbox-gateway database") {
		t.Fatalf("unexpected result for a previous schema: %v", err)
	}
	if !db.Migrator().HasTable("previous") || db.Migrator().HasTable(&bootstrap{}) {
		t.Fatal("previous schema was changed")
	}
	if got, err := os.ReadFile(previousState); err != nil || string(got) != "fixture" {
		t.Fatalf("previous E2B state was changed: %q, %v", got, err)
	}
}

func TestSQLiteInternalTablesDoNotCountAsPreviousSchema(t *testing.T) {
	cfg := config.DBConfig{Path: filepath.Join(t.TempDir(), "gateway.db")}
	dialector, err := dialectorFor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(dialector)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE discarded (id INTEGER PRIMARY KEY AUTOINCREMENT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DROP TABLE discarded").Error; err != nil {
		t.Fatal(err)
	}
	closeDB(db)
	reopened, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	closeDB(reopened)
}

func TestInstalledGatewayRejectsMissingIdentityOrSchema(t *testing.T) {
	for _, query := range []string{
		"DELETE FROM gateway_bootstrap",
		"UPDATE gateway_bootstrap SET installation_id = 'invalid'",
		"DROP TABLE sandboxes",
		"DROP INDEX idx_sandboxes_status",
		"CREATE TABLE unrelated (id INT)",
	} {
		t.Run(query, func(t *testing.T) {
			cfg := config.DBConfig{Path: filepath.Join(t.TempDir(), "gateway.db")}
			db, err := Open(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer closeDB(db)
			if err := db.Exec(query).Error; err != nil {
				t.Fatal(err)
			}
			if reopened, err := Open(cfg); err == nil || reopened != nil {
				t.Fatal("repaired an existing installation")
			}
		})
	}
}

func TestGatewayResumesAfterCreatingSandboxTable(t *testing.T) {
	cfg := config.DBConfig{Path: filepath.Join(t.TempDir(), "gateway.db")}
	dialect, err := dialectorFor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(dialect)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB(db)
	if err := db.Migrator().CreateTable(&bootstrap{}, &models.Sandbox{}); err != nil {
		t.Fatal(err)
	}
	const id = "abcdef1234567890abcdef12"
	if err := db.Create(&bootstrap{ID: 1, InstallationID: id}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := InstallationID(db); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("exposed a pending identity")
	}
	state := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "sandbox"), []byte("owned"), 0600); err != nil {
		t.Fatal(err)
	}
	if adopted, err := Open(cfg, state); err == nil || adopted != nil {
		t.Fatal("bootstrap adopted existing E2B state")
	}
	reopened, err := Open(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB(reopened)
	if got, err := InstallationID(reopened); err != nil || got != id {
		t.Fatalf("identity after resume %q, err %v", got, err)
	}
}

func TestSQLiteBootstrapFailureReleasesLockAndRollsBack(t *testing.T) {
	for _, stage := range []string{"initial inspection", "allocate identity", "create sandbox table", "verify installation", "mark complete"} {
		t.Run(stage, func(t *testing.T) {
			cfg := config.DBConfig{Path: filepath.Join(t.TempDir(), "gateway.db")}
			dialect, err := dialectorFor(cfg)
			if err != nil {
				t.Fatal(err)
			}
			db, err := gorm.Open(dialect)
			if err != nil {
				t.Fatal(err)
			}
			defer closeDB(db)
			injected := errors.New("interrupted " + stage)
			fail := func(tx *gorm.DB) { _ = tx.AddError(injected) }
			switch stage {
			case "initial inspection", "verify installation":
				reads := 0
				err = db.Callback().Row().Before("gorm:row").Register("test:catalog", func(tx *gorm.DB) {
					if !strings.Contains(tx.Statement.SQL.String(), "sqlite_master") {
						return
					}
					reads++
					if stage == "initial inspection" || reads == 2 {
						fail(tx)
					}
				})
			case "allocate identity":
				err = db.Callback().Create().Before("gorm:create").Register("test:identity", fail)
			case "create sandbox table":
				err = db.Callback().Raw().Before("gorm:raw").Register("test:sandboxes", func(tx *gorm.DB) {
					if strings.HasPrefix(tx.Statement.SQL.String(), "CREATE TABLE") && strings.Contains(tx.Statement.SQL.String(), "sandboxes") {
						fail(tx)
					}
				})
			case "mark complete":
				err = db.Callback().Update().Before("gorm:update").Register("test:complete", fail)
			}
			if err != nil {
				t.Fatal(err)
			}
			err = withSchemaLock(db, func(tx *gorm.DB) error { return initializeSchema(tx, nil) })
			if !errors.Is(err, injected) {
				t.Fatalf("initialization did not surface the original failure: %v", err)
			}
			// Another connection must see an empty schema and be able to retry
			// immediately while the failed connection pool remains open.
			observer, err := gorm.Open(dialect)
			if err != nil {
				t.Fatal(err)
			}
			defer closeDB(observer)
			if tables, err := readCatalog(observer); err != nil || len(tables) != 0 {
				t.Fatalf("failed installation left tables %v: %v", tables, err)
			}
			installed, err := Open(cfg)
			if err != nil {
				t.Fatalf("retry after rollback: %v", err)
			}
			defer closeDB(installed)
			if _, err := InstallationID(installed); err != nil {
				t.Fatalf("retry left an incomplete installation: %v", err)
			}
		})
	}
}
