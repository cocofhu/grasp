package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestFreshInstallRetry(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) { checkFailedVolumeBinding(t, driver) })
	}
}

func checkFailedVolumeBinding(t *testing.T, driver config.DatabaseDriver) {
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
	cfg.Storage.BlobsRoot = filepath.Join(root, "blobs")
	cfg.SandboxBackup.LocalDir = filepath.Join(root, "backup")
	conflict := filepath.Join(cfg.SandboxBackup.LocalDir, ".grasp-tenant")
	// Make publication of the second marker fail, then remove only the fault.
	if err := os.MkdirAll(conflict, 0700); err != nil {
		t.Fatal(err)
	}
	opts := storage.Options{Schema: serverschema.New()}
	if svc, err := storage.New(t.Context(), cfg, opts); err == nil {
		_ = svc.Close(t.Context())
		t.Fatal("fault did not fire")
	} else {
		t.Logf("first open: %v", err)
	}
	if err := os.Remove(conflict); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(cfg.Storage.BlobsRoot, ".grasp-tenant"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("marker left behind: %v", err)
	}
	svc, err := storage.New(t.Context(), cfg, opts)
	if err != nil {
		t.Fatalf("cannot retry initialization after correcting the backup directory: %v", err)
	}
	_ = svc.Close(t.Context())
}
