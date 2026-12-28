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
	rejectOtherProduct(t, cfg, dir)
}

func rejectOtherProduct(t *testing.T, cfg config.DatabaseConfig, dir string) {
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
	incomplete := database.NewSchema(serverschema.ProductID, serverschema.Tables()[1:], serverschema.SeedInstallation, serverschema.TenantID)
	if other, err := incomplete.OpenExisting(cfg); err == nil {
		_ = database.Close(other)
		t.Fatal("another schema accepted this installation")
	}
}

func TestReopenRC1AfterRenameRoute(t *testing.T) {
	const rc1 = "b5d10fd23599ff81e5a38730704da9fbb03011764072cafa283e99e1b1ebbe9a"
	if serverschema.ProductID != "8729584a7e3fdebb7207ceb9f74ad3a49d95bda4d6b2fc6a6670d36410851526" {
		t.Skip("only the full product with the rename route succeeds RC1")
	}
	cfg := databasetest.SQLite(filepath.Join(t.TempDir(), "rc1.sqlite"))
	old := database.NewSchema(rc1, serverschema.Tables(), serverschema.SeedInstallation, serverschema.TenantID)
	db, err := old.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	id := database.TenantID(db)
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	current := serverschema.New()
	for _, schema := range []*database.Schema{current, old} {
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
}
