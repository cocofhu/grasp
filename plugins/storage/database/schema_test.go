package database_test

import (
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func testMigrationDrivers(t *testing.T, test func(*testing.T, config.DatabaseConfig)) {
	t.Helper()
	for _, driver := range []config.DatabaseDriver{databasetest.SQLiteDriver, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			cfg := databasetest.Config(driver, filepath.Join(t.TempDir(), "test.db"))
			switch driver {
			case config.DatabaseDriverMySQL:
				cfg.DSN = databasetest.MySQLDSN(t)
			case config.DatabaseDriverPostgres:
				cfg.DSN = databasetest.PostgresDSN(t)
			}
			test(t, cfg)
		})
	}
}

func TestConcurrentOpenAndRestart(t *testing.T) {
	testMigrationDrivers(t, func(t *testing.T, cfg config.DatabaseConfig) {
		done := make(chan error, 2)
		for range 2 {
			go func() {
				db, err := testSchema.Open(cfg)
				if err == nil {
					err = database.Close(db)
				}
				done <- err
			}()
		}
		if err := errors.Join(<-done, <-done); err != nil {
			t.Fatal(err)
		}
		db, err := testSchema.OpenExisting(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&installationschema.Setting{}).Where(&installationschema.Setting{Key: installationschema.KeySystemName}).Update("value", "Custom").Error; err != nil {
			t.Fatal(err)
		}
		if err := database.Close(db); err != nil {
			t.Fatal(err)
		}
		db, err = testSchema.Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		var setting installationschema.Setting
		if err := db.Take(&setting, &installationschema.Setting{Key: installationschema.KeySystemName}).Error; err != nil || setting.Value != "Custom" {
			t.Fatalf("restart overwrote the system name: %+v, %v", setting, err)
		}
	})
}

type pluginItem struct{ ID int }

func (pluginItem) TableName() string { return "plugin_items" }

type indexedItem struct {
	ID    int
	Label string `gorm:"size:100;index"`
}

func (indexedItem) TableName() string { return "plugin_items" }

func TestMigrateSelectedModels(t *testing.T) {
	testMigrationDrivers(t, func(t *testing.T, cfg config.DatabaseConfig) {
		noSeed := func(*gorm.DB) error { return nil }
		initial := database.NewSchema([]any{&pluginItem{}}, noSeed)
		db, err := initial.Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&pluginItem{ID: 7}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.Close(db); err != nil {
			t.Fatal(err)
		}

		models := []any{&indexedItem{}, &installationschema.Setting{}}
		next := database.NewSchema(models, installationschema.Seed)
		db, err = next.Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !db.Migrator().HasColumn(&indexedItem{}, "Label") || !db.Migrator().HasIndex(&indexedItem{}, "Label") || !db.Migrator().HasTable(&installationschema.Setting{}) {
			t.Fatal("missing new plugin column, index or table")
		}
		if err := database.Close(db); err != nil {
			t.Fatal(err)
		}
		db, err = database.NewSchema([]any{&installationschema.Setting{}}, installationschema.Seed).Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		if err := db.First(&indexedItem{}, 7).Error; err != nil {
			t.Fatal("removed plugin lost its data", err)
		}
	})
}

func TestSeedFailureStopsOpen(t *testing.T) {
	failure := errors.New("failed to seed")
	cfg := databasetest.SQLite(filepath.Join(t.TempDir(), "failed.db"))
	failing := database.NewSchema([]any{&pluginItem{}}, func(*gorm.DB) error { return failure })
	if db, err := failing.Open(cfg); db != nil || !errors.Is(err, failure) {
		t.Fatalf("open got %p, %v", db, err)
	}
	db, err := testSchema.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
}
