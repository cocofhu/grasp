package serverschema_test

import (
	"path/filepath"
	"strings"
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
	var id string
	if err := db.Raw("SELECT product_id FROM grasp_bootstrap WHERE id = 1").Scan(&id).Error; err != nil {
		t.Fatal(err)
	}
	if id != serverschema.DataID {
		t.Fatalf("installation stored %s, want data ID %s", id, serverschema.DataID)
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
	opened, err := catalog.OpenExisting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Close(opened); err != nil {
		t.Fatal(err)
	}
	rejectOtherProduct(t, cfg)
}

func rejectOtherProduct(t *testing.T, cfg config.DatabaseConfig) {
	t.Helper()
	otherProfile := database.NewSchema(strings.Repeat("a", 64), serverschema.Tables(), serverschema.SeedInstallation, serverschema.TenantID)
	if other, err := otherProfile.OpenExisting(cfg); err == nil {
		_ = database.Close(other)
		t.Fatal("accepted a different product with identical tables")
	}
	if other, err := otherProfile.Open(cfg); err == nil {
		_ = database.Close(other)
		t.Fatal("replaced a different product with identical tables")
	}
	incomplete := database.NewSchema(serverschema.DataID, serverschema.Tables()[1:], serverschema.SeedInstallation, serverschema.TenantID)
	if other, err := incomplete.OpenExisting(cfg); err == nil {
		_ = database.Close(other)
		t.Fatal("another schema accepted this installation")
	}
}

func TestReopenCompatibleDataIDs(t *testing.T) {
	for _, alias := range serverschema.CompatibleDataIDs() {
		t.Run(alias[:8], func(t *testing.T) {
			cfg := databasetest.SQLite(filepath.Join(t.TempDir(), "alias.sqlite"))
			old := database.NewSchema(alias, serverschema.Tables(), serverschema.SeedInstallation, serverschema.TenantID)
			db, err := old.Open(cfg)
			if err != nil {
				t.Fatal(err)
			}
			id := database.TenantID(db)
			if err := database.Close(db); err != nil {
				t.Fatal(err)
			}
			for _, schema := range []*database.Schema{serverschema.New(), old} {
				db, err := schema.OpenExisting(cfg)
				if err != nil {
					t.Fatal(err)
				}
				if database.TenantID(db) != id || id == "" {
					t.Fatal("installation changed")
				}
				if err := database.Close(db); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
