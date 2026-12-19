package database_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/identity"
	identityschema "github.com/cocofhu/grasp/internal/identity/schema"
	"github.com/cocofhu/grasp/internal/models"

	"gorm.io/gorm"
)

func TestKnownSQLiteBaselineAppliesAdditiveSchemaChanges(t *testing.T) {
	cfg := config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "grasp.db")}
	db, err := testSchema.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE workspaces SET name = 'Existing workspace'").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE workspaces DROP COLUMN description").Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	db, err = testSchema.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	if !db.Migrator().HasColumn(&models.Workspace{}, "description") {
		t.Fatal("reopen did not restore the additive workspace field")
	}
	var workspace models.Workspace
	if err := db.Take(&workspace).Error; err != nil || workspace.Name != "Existing workspace" {
		t.Fatalf("reopen changed the existing workspace: %v", err)
	}
}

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
	db, err := database.OpenExisting(cfg)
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
	if err := db.Raw("SELECT id FROM old_table").Scan(&id).Error; err != nil || id != 7 || db.Migrator().HasTable(&database.SchemaBaselineForTest{}) {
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

func TestPendingBaselineCanResume(t *testing.T) {
	db, err := database.ConnectForTest(config.DatabaseConfig{Path: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	identityTables, _ := identityschema.Tables()
	if err := db.Migrator().CreateTable(&database.SchemaBaselineForTest{}, identityTables[0]); err != nil {
		t.Fatal(err)
	}
	if err := database.WithSchemaLockForTest(db, func(tx *gorm.DB) error { return testSchema.InitializeSchemaForTest(tx, nil) }); err != nil {
		t.Fatal(err)
	}
	if ready, err := database.SchemaReadyForTest(db); err != nil || !ready {
		t.Fatalf("baseline did not finish: %v", err)
	}
}

// A v1 installation must remain readable by its original binary. Neither the
// fresh-install path nor deployment commands may adopt or alter that schema.
func TestPreviousInstallationIsUntouched(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			base := t.TempDir()
			cfg := config.DatabaseConfig{Driver: driver, Path: filepath.Join(base, "old.db")}
			switch driver {
			case config.DatabaseDriverSQLite:
			case config.DatabaseDriverMySQL:
				cfg.DSN = databasetest.MySQLDSN(t)
			case config.DatabaseDriverPostgres:
				cfg.DSN = databasetest.PostgresDSN(t)
			}
			seedPreviousInstallation(t, cfg)
			root := filepath.Join(base, "payloads")
			if db, err := testSchema.OpenWithFiles(cfg, root); err == nil || db != nil {
				t.Fatal("initialized over a v1 installation")
			}
			if db, err := database.OpenExisting(cfg); err == nil || db != nil {
				t.Fatal("deployment command opened a v1 installation")
			}
			if _, err := os.Stat(root); !os.IsNotExist(err) {
				t.Fatal("created a payload directory for an older installation")
			}
			assertPreviousInstallation(t, cfg)
		})
	}
}

func seedPreviousInstallation(t *testing.T, cfg config.DatabaseConfig) {
	t.Helper()
	db, err := database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"CREATE TABLE grasp_schema_v1 (id INTEGER PRIMARY KEY)",
		"INSERT INTO grasp_schema_v1 VALUES (1)",
		"CREATE TABLE solo_sessions (id VARCHAR(32) PRIMARY KEY, title TEXT)",
		"INSERT INTO solo_sessions VALUES ('saved','keep me')",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
}

func assertPreviousInstallation(t *testing.T, cfg config.DatabaseConfig) {
	t.Helper()
	db, err := database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	var title string
	if err := db.Raw("SELECT title FROM solo_sessions WHERE id='saved'").Scan(&title).Error; err != nil || title != "keep me" {
		t.Fatalf("legacy session data changed: %q %v", title, err)
	}
	if !db.Migrator().HasTable("grasp_schema_v1") || db.Migrator().HasTable(&database.SchemaBaselineForTest{}) || db.Migrator().HasTable("projects") || db.Migrator().HasColumn(&models.SoloSession{}, "project_id") {
		t.Fatal("legacy schema changed")
	}
}

// The old catalog used the same table name as the new project aggregate.
// AutoMigrate would silently mix two unrelated kinds of data.
func TestRejectsV2RepositoryCatalogWithoutChangingIt(t *testing.T) {
	cfg := config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "v2.db")}
	db, err := database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"CREATE TABLE grasp_schema_v2 (id INTEGER PRIMARY KEY)",
		"INSERT INTO grasp_schema_v2 VALUES (1)",
		"CREATE TABLE projects (id TEXT PRIMARY KEY, repo_url TEXT)",
		"INSERT INTO projects VALUES ('repo', 'example.git')",
		"CREATE TABLE folders (id TEXT PRIMARY KEY, name TEXT)",
		"INSERT INTO folders VALUES ('shared', 'Existing project')",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	if opened, err := testSchema.Open(cfg); err == nil || opened != nil {
		t.Fatal("adopted the v2 catalog as projects")
	}
	db, err = database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	var count int
	err = db.Raw("SELECT count(*) FROM projects, folders WHERE repo_url = 'example.git' AND folders.name = 'Existing project'").Scan(&count).Error
	if err != nil || count != 1 || db.Migrator().HasTable("repositories") || db.Migrator().HasTable(&database.SchemaBaselineForTest{}) {
		t.Fatalf("v2 catalog changed, rows = %d, err = %v", count, err)
	}
}

// The previous projects table requires a column omitted by every new insert.
// Opening it as the current schema would break project creation after startup.
func TestRejectsV3ProjectSchema(t *testing.T) {
	cfg := config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "v3.db")}
	db, err := database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"CREATE TABLE grasp_schema_v3 (id INTEGER PRIMARY KEY)",
		"INSERT INTO grasp_schema_v3 VALUES (1)",
		"CREATE TABLE projects (id TEXT PRIMARY KEY, personal BOOLEAN NOT NULL)",
		"INSERT INTO projects VALUES ('keep', true)",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	if opened, err := testSchema.Open(cfg); err == nil || opened != nil {
		t.Fatal("adopted the v3 project table")
	}
	db, err = database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	var count int
	err = db.Raw("SELECT count(*) FROM projects WHERE id = 'keep' AND personal").Scan(&count).Error
	if err != nil || count != 1 || db.Migrator().HasTable(&database.SchemaBaselineForTest{}) {
		t.Fatalf("v3 project data changed, rows = %d, err = %v", count, err)
	}
}

// A pre-session schema has the same table names but incompatible ownership.
func TestRejectsV4BeforeChangingArtifacts(t *testing.T) {
	cfg := config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "v4.db")}
	db, err := database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"CREATE TABLE grasp_schema_v4 (id INTEGER PRIMARY KEY)", "INSERT INTO grasp_schema_v4 VALUES (1)", "CREATE TABLE artifacts (id TEXT PRIMARY KEY)", "INSERT INTO artifacts VALUES ('keep')"} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	if opened, err := testSchema.Open(cfg); err == nil || opened != nil {
		t.Fatal("opened previous schema")
	}
	db, err = database.ConnectForTest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	var id string
	if err := db.Raw("SELECT id FROM artifacts").Scan(&id).Error; err != nil || id != "keep" || db.Migrator().HasColumn("artifacts", "session_id") || db.Migrator().HasTable(&database.SchemaBaselineForTest{}) {
		t.Fatalf("changed previous installation: %q, %v", id, err)
	}
}
