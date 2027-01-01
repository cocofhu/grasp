package database_test

import (
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"gorm.io/gorm/schema"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestAdditiveUpgrade(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{databasetest.SQLiteDriver, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			checkAdditiveUpgrade(t, driver)
		})
	}
}

func checkAdditiveUpgrade(t *testing.T, driver config.DatabaseDriver) {
	t.Helper()
	cfg := databasetest.SQLite(filepath.Join(t.TempDir(), "old.db"))
	switch driver {
	case config.DatabaseDriverMySQL:
		cfg = config.DatabaseConfig{Driver: driver, DSN: databasetest.MySQLDSN(t)}
	case config.DatabaseDriverPostgres:
		cfg = config.DatabaseConfig{Driver: driver, DSN: databasetest.PostgresDSN(t)}
	}
	const source = "b5d10fd23599ff81e5a38730704da9fbb03011764072cafa283e99e1b1ebbe9a"
	additions := serverschema.ProjectUpgradeSources()
	if additions == nil {
		t.Skip("requires the full data contract")
	}
	var old []any
	var added any
	for _, model := range serverschema.Tables() {
		table, err := schema.Parse(model, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(additions[source], table.Table) {
			added = model
		} else {
			old = append(old, model)
		}
	}
	db, err := database.NewSchema(source, old, serverschema.SeedInstallation, serverschema.TenantID).Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	id := database.TenantID(db)
	if err := db.Migrator().CreateTable(added); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	target := serverschema.New()
	if err := target.UpgradeAdditive(cfg, nil); err == nil {
		t.Fatal("unexpected upgrade")
	}
	for range 2 {
		if err := target.UpgradeAdditive(cfg, additions); err != nil {
			t.Fatal(err)
		}
	}
	db, err = target.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	if database.TenantID(db) != id {
		t.Fatal("tenant changed")
	}

}
