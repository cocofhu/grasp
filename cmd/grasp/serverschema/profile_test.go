package serverschema_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestProductBootstrapAndReopen(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{databasetest.SQLiteDriver, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			verifyProduct(t, driver)
		})
	}
}

func verifyProduct(t *testing.T, driver config.DatabaseDriver) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.DatabaseConfig{Driver: driver, MaxOpenConns: 3}
	switch driver {
	case config.DatabaseDriverMySQL:
		cfg.DSN = databasetest.MySQLDSN(t)
	case config.DatabaseDriverPostgres:
		cfg.DSN = databasetest.PostgresDSN(t)
	default:
		cfg.Connector = databasetest.SQLite(filepath.Join(dir, "product.sqlite")).Connector
	}
	catalog := serverschema.New()
	db, err := catalog.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	want := 3
	if driver == databasetest.SQLiteDriver {
		want = 1
	}
	if got := pool.Stats().MaxOpenConnections; got != want {
		t.Fatalf("pool size %d, want %d", got, want)
	}
	drawer := plugintest.Selected("page-harness") && plugintest.Selected("web")
	for table, present := range map[string]bool{
		"embed_tickets": drawer, "embed_sessions": drawer,
		"conversations": true, "accounts": true,
		"session_preview_ports": true, "preview_issues": true,
		"token_usage_events": true, "token_usage_reports": true,
		"artifacts":                  plugintest.Selected("artifact"),
		"workspace_change_snapshots": plugintest.Selected("workspace-changes"),
	} {
		if db.Migrator().HasTable(table) != present {
			t.Errorf("table %s: expected presence %v", table, present)
		}
	}
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	opened, err := catalog.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Close(opened); err != nil {
		t.Fatal(err)
	}
}
