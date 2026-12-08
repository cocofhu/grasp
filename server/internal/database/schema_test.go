package database_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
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
