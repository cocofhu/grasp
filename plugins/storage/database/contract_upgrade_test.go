package database_test

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// main at 5877edafb had the same 56 tables, but still registered the shared
// Agent routes. Keep the fixture independent of the production migration plan.
const sharedAgentProduct = "2fff8fb6fdcc8e1bbaf1a1d92107dfc36719b81830a27d97ff091cb0abd5f255"

const beforePreviewRemoval = "de4e0e809b4233267e0765c765e06383015514c13532a9703585fc5cdc59da04"
const beforeProjectRename = "706314635914125c51a1085ac9184c48a52487a3e6bdf64f1e54b773bddda607"
const afterProjectRename = "3a5bc9cf2dab0e4fb248cca70b1d933316ba8c36dcf5b1917f0e27b2d0ef7f40"

func contractInstallation(t *testing.T, driver config.DatabaseDriver, product string) config.DatabaseConfig {
	t.Helper()
	if serverschema.DataID != beforePreviewRemoval {
		t.Skip("requires the full data contract")
	}
	cfg := databasetest.SQLite(filepath.Join(t.TempDir(), "main.db"))
	switch driver {
	case config.DatabaseDriverMySQL:
		cfg = config.DatabaseConfig{Driver: driver, DSN: databasetest.MySQLDSN(t)}
	case config.DatabaseDriverPostgres:
		cfg = config.DatabaseConfig{Driver: driver, DSN: databasetest.PostgresDSN(t)}
	}
	old := database.NewSchema(product, serverschema.Tables(), serverschema.SeedInstallation, serverschema.TenantID)
	db, err := old.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.TenantID = database.TenantID(db)
	if err := db.Exec("INSERT INTO conversation_auto_titles (tenant_id, session_id, has_text) VALUES (?, ?, ?)", cfg.TenantID, "kept", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func verifyContract(t *testing.T, cfg config.DatabaseConfig, want string) {
	t.Helper()
	db, err := serverschema.New().Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	}()
	var row database.BootstrapForTest
	if err := db.First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.ProductID != want || !row.Complete || database.TenantID(db) != cfg.TenantID {
		t.Fatal("unexpected installation metadata")
	}
	var hasText bool
	if err := db.Raw("SELECT has_text FROM conversation_auto_titles WHERE tenant_id=? AND session_id=?", cfg.TenantID, "kept").Scan(&hasText).Error; err != nil || !hasText {
		t.Fatalf("lost data from the 56th table: %v", err)
	}
}

func TestSharedAgentContractUpgrade(t *testing.T) {
	checkContractUpgrade(t, sharedAgentProduct, serverschema.DataID)
}

func TestPreviewRemovalContractUpgrade(t *testing.T) {
	checkContractUpgrade(t, beforePreviewRemoval, beforePreviewRemoval)
}

func TestProjectRenameContractUpgrade(t *testing.T) {
	checkContractUpgrade(t, beforeProjectRename, beforeProjectRename)
}

func TestLastProductContractUpgrade(t *testing.T) {
	checkContractUpgrade(t, afterProjectRename, afterProjectRename)
}

func TestDataAliasRequiresCompleteMatchingInstallation(t *testing.T) {
	for _, change := range []string{
		"UPDATE grasp_bootstrap SET complete = false",
		"UPDATE grasp_bootstrap SET fingerprint = 'wrong'",
		"DROP TABLE conversation_auto_titles",
	} {
		t.Run(change, func(t *testing.T) {
			cfg := contractInstallation(t, databasetest.SQLiteDriver, afterProjectRename)
			db, err := serverschema.New().OpenExisting(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(change).Error; err != nil {
				t.Fatal(err)
			}
			if err := database.Close(db); err != nil {
				t.Fatal(err)
			}
			if db, err := serverschema.New().Open(cfg); err == nil {
				_ = database.Close(db)
				t.Fatal("reopened a mismatched installation")
			}
			if err := serverschema.New().UpgradeAdditive(cfg, serverschema.ProjectUpgradeSources()); err == nil {
				t.Fatal("upgraded a mismatched installation")
			}
		})
	}
}

func checkContractUpgrade(t *testing.T, source, want string) {
	t.Helper()
	for _, driver := range []config.DatabaseDriver{databasetest.SQLiteDriver, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			cfg := contractInstallation(t, driver, source)
			verifyContract(t, cfg, source)
			for range 2 {
				if err := serverschema.New().UpgradeAdditive(cfg, serverschema.ProjectUpgradeSources()); err != nil {
					t.Fatal(err)
				}
				verifyContract(t, cfg, want)
			}
		})
	}
}

func TestSharedAgentContractUpgradeOnline(t *testing.T) {
	checkContractUpgradeOnline(t, sharedAgentProduct, serverschema.DataID)
}

func TestPreviewRemovalContractUpgradeOnline(t *testing.T) {
	checkContractUpgradeOnline(t, beforePreviewRemoval, beforePreviewRemoval)
}

func TestProjectRenameContractUpgradeOnline(t *testing.T) {
	checkContractUpgradeOnline(t, beforeProjectRename, beforeProjectRename)
}

func TestLastProductContractUpgradeOnline(t *testing.T) {
	checkContractUpgradeOnline(t, afterProjectRename, afterProjectRename)
}

func checkContractUpgradeOnline(t *testing.T, source, want string) {
	t.Helper()
	cfg := contractInstallation(t, config.DatabaseDriverPostgres, source)
	verifyContract(t, cfg, source)
	db, err := serverschema.New().OpenExisting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	}()
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE conversation_auto_titles SET has_text = ? WHERE session_id = ?", true, "kept").Error; err != nil {
			return err
		}
		return serverschema.UpgradeOnline(t.Context(), cfg)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := serverschema.UpgradeOnline(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	verifyContract(t, cfg, want)
}

func TestSharedAgentContractRejectsDrift(t *testing.T) {
	cfg := contractInstallation(t, config.DatabaseDriverPostgres, sharedAgentProduct)
	db, err := serverschema.New().OpenExisting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	}()
	if err := db.Exec("CREATE TABLE unreviewed (id integer)").Error; err != nil {
		t.Fatal(err)
	}
	if err := serverschema.UpgradeOnline(t.Context(), cfg); err == nil {
		t.Fatal("accepted drift online")
	}
	if err := serverschema.New().UpgradeAdditive(cfg, serverschema.ProjectUpgradeSources()); err == nil {
		t.Fatal("accepted drift offline")
	}
	if other, err := serverschema.New().Open(cfg); err == nil {
		_ = database.Close(other)
		t.Fatal("opened a drifted installation")
	}
}
