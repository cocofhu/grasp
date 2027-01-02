package database

import (
	"errors"
	"sandbox-gateway/internal/config"
	"strings"
	"sync"
	"testing"

	"gorm.io/driver/postgres"

	"sandbox-gateway/internal/models"

	"sandbox-gateway/internal/dbtest"

	"gorm.io/gorm"
)

func TestPostgresRejectsSchemaDriftWithoutChangingSandboxOrIdentity(t *testing.T) {
	cfg, _ := dbtest.Postgres(t)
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
	firstDB, _ := dbtest.Postgres(t)
	secondDB, _ := dbtest.Postgres(t)
	getIdentity := func(cfg config.DBConfig) string {
		t.Helper()
		db, err := Open(cfg)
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
	first := getIdentity(firstDB)
	if first != getIdentity(firstDB) || first == getIdentity(secondDB) {
		t.Fatal("reopen changed the installation identity or two databases share one identity")
	}
}

func TestPostgresFreshSchemaSerializesStartup(t *testing.T) {
	cfg, _ := dbtest.Postgres(t)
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
	cfg, _ := dbtest.Postgres(t)
	dialector := postgres.Open(cfg.DSN)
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

func TestPostgresRollsBackBootstrapWhenSandboxSchemaFails(t *testing.T) {
	dialector := testPostgresDialect(t)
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
		return initializeSchema(tx)
	})
	if err == nil || !strings.Contains(err.Error(), "sandboxes") {
		t.Fatalf("expected sandbox schema creation to fail, got %v", err)
	}
	if db.Migrator().HasTable(&bootstrap{}) {
		t.Fatal("failed PostgreSQL bootstrap left a baseline table")
	}
}

func TestInstalledGatewayRejectsMissingIdentityOrSchema(t *testing.T) {
	for _, query := range []string{
		"DELETE FROM gateway_bootstrap",
		"UPDATE gateway_bootstrap SET installation_id = 'invalid'",
		"DROP TABLE sandboxes", "DROP TABLE gateway_state",
		"DROP INDEX idx_sandboxes_status",
		"CREATE TABLE unrelated (id INT)",
	} {
		t.Run(query, func(t *testing.T) {
			cfg, _ := dbtest.Postgres(t)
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
	cfg, _ := dbtest.Postgres(t)
	dialect := postgres.Open(cfg.DSN)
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
	reopened, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB(reopened)
	if got, err := InstallationID(reopened); err != nil || got != id {
		t.Fatalf("identity after resume %q, err %v", got, err)
	}
}

func TestPostgresBootstrapFailureReleasesLockAndRollsBack(t *testing.T) {
	for _, stage := range []string{"initial inspection", "allocate identity", "create sandbox table", "verify installation", "mark complete"} {
		t.Run(stage, func(t *testing.T) {
			cfg, _ := dbtest.Postgres(t)
			dialect := postgres.Open(cfg.DSN)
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
					if !strings.Contains(tx.Statement.SQL.String(), "information_schema.tables") {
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
			err = withSchemaLock(db, func(tx *gorm.DB) error { return initializeSchema(tx) })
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

func testPostgresDialect(t *testing.T) gorm.Dialector {
	t.Helper()
	cfg, _ := dbtest.Postgres(t)
	return postgres.Open(cfg.DSN)
}

func TestResumeAfterCreatingGatewayState(t *testing.T) {
	cfg, conn := dbtest.Postgres(t)
	db, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	id, err := InstallationID(db)
	closeDB(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), "UPDATE gateway_bootstrap SET complete=false"); err != nil {
		t.Fatal(err)
	}
	db, err = Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB(db)
	if got, err := InstallationID(db); err != nil || got != id {
		t.Fatal("installation changed during resume", err)
	}
}
