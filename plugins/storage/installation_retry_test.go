package storage_test

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestFreshInstallRetry(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) { checkFailedNamespaceBinding(t, driver) })
	}
}

func installConfig(t *testing.T, driver config.DatabaseDriver) *config.Config {
	t.Helper()
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Driver = driver
	switch driver {
	case config.DatabaseDriverMySQL:
		cfg.Database.DSN = databasetest.MySQLDSN(t)
	case config.DatabaseDriverPostgres:
		cfg.Database.DSN = databasetest.PostgresDSN(t)
	}
	cfg.Database.Path = filepath.Join(root, "db.sqlite")
	cfg.Storage.S3 = databasetest.S3Server(t)

	return cfg
}

func checkFailedNamespaceBinding(t *testing.T, driver config.DatabaseDriver) {
	cfg := installConfig(t, driver)
	schema := serverschema.New()
	injected := errors.New("lost response")
	var id string
	_, err := schema.OpenWithNamespace(cfg.Database, func(pending string, existing bool) error {
		if existing {
			t.Fatal("completed without binding")
		}
		id = pending
		return injected
	})
	if !errors.Is(err, injected) || id == "" {
		t.Fatalf("missing interruption: %v", err)
	}
	assertInstallResumes(t, cfg, id)
}

func TestFinalUpdateRetry(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			cfg := installConfig(t, driver)
			id := failFinalUpdate(t, cfg)
			assertInstallResumes(t, cfg, id)
		})
	}
}

func failFinalUpdate(t *testing.T, cfg *config.Config) string {
	t.Helper()
	var id string
	injected := errors.New("final update failed")
	seed := func(db *gorm.DB) error {
		if err := serverschema.SeedInstallation(db); err != nil {
			return err
		}
		installed, err := serverschema.TenantID(db)
		if err != nil {
			return err
		}
		id = installed
		return db.Callback().Update().Before("gorm:update").Register("storage_test:finish", func(tx *gorm.DB) {
			if tx.Statement.Table == "grasp_bootstrap" {
				_ = tx.AddError(injected)
			}
		})
	}
	opts := storage.Options{Schema: database.NewSchema(serverschema.ProductID, serverschema.Tables(), seed, serverschema.TenantID)}
	svc, err := storage.New(t.Context(), cfg, opts)
	if err == nil {
		_ = svc.Close(t.Context())
		t.Fatal("final update succeeded despite the fault")
	}
	if !errors.Is(err, injected) || id == "" {
		t.Fatalf("expected injected error after publication, got %v", err)
	}
	return id
}

func assertInstallResumes(t *testing.T, cfg *config.Config, id string) {
	t.Helper()
	svc, err := storage.New(t.Context(), cfg, storage.Options{Schema: serverschema.New()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Close(t.Context()) }()
	if database.TenantID(svc.DB) != id {
		t.Fatal("retry replaced the persisted identity")
	}
}

func TestConcurrentNamespaceInstallation(t *testing.T) {
	cfg := installConfig(t, config.DatabaseDriverSQLite)
	ids := make(chan string, 2)
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			svc, err := storage.New(t.Context(), cfg, storage.Options{Schema: serverschema.New()})
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = svc.Close(t.Context()) }()
			ids <- database.TenantID(svc.DB)
		})
	}
	group.Wait()
	close(ids)
	if a, b := <-ids, <-ids; a == "" || a != b {
		t.Fatalf("installation IDs %q and %q", a, b)
	}
}
