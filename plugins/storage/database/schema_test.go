package database_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	identityschema "github.com/cocofhu/grasp/plugins/identity/accounts/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestFreshSQLiteConcurrentOpenAndRestart(t *testing.T) {
	dir := t.TempDir()
	cfg := config.DatabaseConfig{Path: filepath.Join(dir, "grasp.db")}
	payloads := filepath.Join(dir, "payloads")
	ids := make(chan string, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			db, err := testSchema.OpenWithFiles(cfg, payloads)
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = database.Close(db) }()
			identity, err := identity.NewAuth(db, nil).Ports.Installation.InstallationID(t.Context())
			if err != nil {
				t.Error(err)
				return
			}
			ids <- identity
		})
	}
	workers.Wait()
	close(ids)
	first := <-ids
	second := <-ids
	if first == "" || first != second {
		t.Fatalf("expected the same installation ID, got %q and %q", first, second)
	}
	db, err := testSchema.OpenExisting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	if identity, err := identity.NewAuth(db, nil).Ports.Installation.InstallationID(t.Context()); err != nil || identity != first {
		t.Fatalf("installation did not survive reopening: %v", err)
	}
}

func TestRejectsPreviousSchemaAndNonemptyData(t *testing.T) {
	dir := t.TempDir()
	cfg := config.DatabaseConfig{Path: filepath.Join(dir, "grasp.db")}
	db, err := database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE old_table (id INT PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO old_table (id) VALUES (7)").Error; err != nil {
		t.Fatal(err)
	}
	_ = database.Close(db)
	root := filepath.Join(dir, "files")
	if rejected, err := testSchema.OpenWithFiles(cfg, root); err == nil || rejected != nil {
		t.Fatal("opened a previous schema")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("payload storage touched before rejection")
	}
	db, err = database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	var id int
	if err := db.Raw("SELECT id FROM old_table").Scan(&id).Error; err != nil || id != 7 || db.Migrator().HasTable(&database.BootstrapForTest{}) {
		t.Fatal("previous database contents changed")
	}
	if err := os.WriteFile(filepath.Join(dir, "previous-data"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Path = filepath.Join(t.TempDir(), "empty.db")
	if rejected, err := testSchema.OpenWithFiles(cfg, root, dir); err == nil || rejected != nil {
		t.Fatal("adopted previous application data")
	}
}

func TestPendingInstallationCanResume(t *testing.T) {
	db, err := database.ConnectForTest(config.DatabaseConfig{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	identityTables := identityschema.Tables()
	if err := testSchema.StartBootstrapForTest(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().CreateTable(identityTables[0]); err != nil {
		t.Fatal(err)
	}
	if err := database.WithSchemaLockForTest(db, func(tx *gorm.DB) error { return testSchema.InitializeSchemaForTest(tx, nil) }); err != nil {
		t.Fatal(err)
	}
	if ready, err := database.SchemaReadyForTest(testSchema, db); err != nil || !ready {
		t.Fatalf("installation did not finish: %v", err)
	}
}

// Exercise startup and deployment commands against the same, independently
// modified database. Neither path may repair the table or rewrite data.
func TestInstalledSchemaRejectsDrift(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			root := t.TempDir()
			cfg := config.DatabaseConfig{Driver: driver, Path: filepath.Join(root, "app.db")}
			switch driver {
			case config.DatabaseDriverSQLite:
			case config.DatabaseDriverMySQL:
				cfg.DSN = databasetest.MySQLDSN(t)
			case config.DatabaseDriverPostgres:
				cfg.DSN = databasetest.PostgresDSN(t)
			}
			files := filepath.Join(root, "payloads")
			db, err := testSchema.OpenWithFiles(cfg, files)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = database.Close(db) }()
			if err := db.Exec("UPDATE installation_profiles SET name = 'saved'").Error; err != nil {
				t.Fatal(err)
			}
			if deployment, err := testSchema.OpenExisting(cfg); err != nil {
				t.Fatal(err)
			} else {
				_ = database.Close(deployment)
			}
			if err := db.Exec("ALTER TABLE installation_profiles DROP COLUMN description").Error; err != nil {
				t.Fatal(err)
			}
			assertRefused(t, cfg, files)
			var name string
			if err := db.Raw("SELECT name FROM installation_profiles").Scan(&name).Error; err != nil || name != "saved" || db.Migrator().HasColumn("installation_profiles", "description") {
				t.Fatalf("startup modified a divergent installation: name=%q err=%v", name, err)
			}
		})
	}
}

func assertRefused(t *testing.T, cfg config.DatabaseConfig, files string) {
	t.Helper()
	if db, err := testSchema.OpenWithFiles(cfg, files); err == nil || db != nil {
		t.Fatal("startup adopted a different schema")
	}
	if db, err := testSchema.OpenExisting(cfg); err == nil || db != nil {
		t.Fatal("deployment opened a different schema")
	}
}

func TestInstallationRequiresExactStructureAndIdentity(t *testing.T) {
	for _, query := range []string{
		"DELETE FROM grasp_bootstrap",
		"UPDATE grasp_bootstrap SET fingerprint = 'wrong'",
		"INSERT INTO grasp_bootstrap SELECT 2, product_id, fingerprint, complete FROM grasp_bootstrap",
		"DROP TABLE task_spaces",
		"DROP INDEX idx_delivery_turn",
		"CREATE UNIQUE INDEX new_index ON installation_profiles(name)",
		"ALTER TABLE artifacts ADD COLUMN unexpected TEXT",
		"CREATE TABLE foreign_table (id INT)",
		"CREATE VIEW foreign_view AS SELECT 1",
	} {
		t.Run(query, func(t *testing.T) {
			root := t.TempDir()
			cfg := config.DatabaseConfig{Path: filepath.Join(root, "app.db")}
			db, err := testSchema.OpenSQLiteTest(cfg.Path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = database.Close(db) }()
			if err := db.Exec(query).Error; err != nil {
				t.Fatal(err)
			}
			assertRefused(t, cfg, filepath.Join(root, "payloads"))
		})
	}
}

func TestInterruptedInstallationRequiresMatchingTablesAndEmptyStorage(t *testing.T) {
	root := t.TempDir()
	cfg := config.DatabaseConfig{Path: filepath.Join(root, "pending.db")}
	db, err := database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	if err := testSchema.StartBootstrapForTest(db); err != nil {
		t.Fatal(err)
	}
	files := t.TempDir()
	if err := os.WriteFile(filepath.Join(files, "preserve"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	assertRefused(t, cfg, files)
	if err := db.Exec("CREATE TABLE projects (id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	assertRefused(t, cfg, t.TempDir())
	if db.Migrator().HasTable("installation_profiles") || db.Migrator().HasColumn("projects", "name") {
		t.Fatal("bootstrap wrote to an unrecognized partial installation")
	}
}

func TestInterruptedBeforeMetadataInsert(t *testing.T) {
	cfg := config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "pending.db")}
	db, err := database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().CreateTable(&database.BootstrapForTest{}); err != nil {
		t.Fatal(err)
	}
	_ = database.Close(db)
	db, err = testSchema.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	if ready, err := database.SchemaReadyForTest(testSchema, db); err != nil || !ready {
		t.Fatalf("incomplete installation: %v", err)
	}
}
