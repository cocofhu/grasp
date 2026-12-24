package storage_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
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
		t.Run(string(driver), func(t *testing.T) { checkFailedVolumeBinding(t, driver) })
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
	cfg.Storage.BlobsRoot = filepath.Join(root, "blobs")
	cfg.SandboxBackup.LocalDir = filepath.Join(root, "backup")
	return cfg
}

func checkFailedVolumeBinding(t *testing.T, driver config.DatabaseDriver) {
	cfg := installConfig(t, driver)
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

func TestFinalUpdateRetry(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			cfg := installConfig(t, driver)
			id, markers := failFinalUpdate(t, cfg)
			for _, marker := range markers {
				if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("failed update left %s: %v", marker, err)
				}
			}
			assertInstallResumes(t, cfg, id, markers)
		})
	}
}

func failFinalUpdate(t *testing.T, cfg *config.Config) (string, []string) {
	t.Helper()
	var id string
	injected := errors.New("final update failed")
	markers := []string{filepath.Join(cfg.Storage.BlobsRoot, ".grasp-tenant"), filepath.Join(cfg.SandboxBackup.LocalDir, ".grasp-tenant")}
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
				verifyMarkers(t, id, markers)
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
	return id, markers
}

func assertInstallResumes(t *testing.T, cfg *config.Config, id string, markers []string) {
	t.Helper()
	svc, err := storage.New(t.Context(), cfg, storage.Options{Schema: serverschema.New()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Close(t.Context()) }()
	if database.TenantID(svc.DB) != id {
		t.Fatal("retry replaced the persisted identity")
	}
	verifyMarkers(t, id, markers)
}

func verifyMarkers(t *testing.T, id string, markers []string) {
	t.Helper()
	for _, marker := range markers {
		if contents, err := os.ReadFile(marker); err != nil || string(contents) != id {
			t.Fatalf("marker %s missing or changed: %v", marker, err)
		}
	}
}

func TestInterruptedVolumePublication(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
	}{
		{"partial", 1},
		{"all", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := installConfig(t, config.DatabaseDriverSQLite)
			cfg.SandboxBackup.LocalDir = filepath.Join(cfg.Storage.BlobsRoot, "backups")
			id, markers := failFinalUpdate(t, cfg)
			// Simulate exit between link publication and transaction commit.
			for _, marker := range markers[:tc.count] {
				if err := os.WriteFile(marker, []byte(id), 0600); err != nil {
					t.Fatal(err)
				}
			}
			assertInstallResumes(t, cfg, id, markers)
		})
	}
}

func TestPendingInstallationRejectsUnrelatedFiles(t *testing.T) {
	cfg := installConfig(t, config.DatabaseDriverSQLite)
	id, markers := failFinalUpdate(t, cfg)
	for path, contents := range map[string]string{
		markers[0]: "another-installation",
		filepath.Join(cfg.Storage.BlobsRoot, "previous"):                  id,
		filepath.Join(cfg.Storage.BlobsRoot, "payloads", ".grasp-tenant"): id,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		if svc, err := storage.New(t.Context(), cfg, storage.Options{Schema: serverschema.New()}); err == nil {
			_ = svc.Close(t.Context())
			t.Fatalf("adopted %s", path)
		}
		verifyMarkers(t, contents, []string{path})
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	assertInstallResumes(t, cfg, id, markers)
}

func TestConcurrentVolumeInstallation(t *testing.T) {
	cfg := installConfig(t, config.DatabaseDriverSQLite)
	ids := make(chan string, 2)
	var workers sync.WaitGroup
	for range cap(ids) {
		workers.Go(func() {
			svc, err := storage.New(t.Context(), cfg, storage.Options{Schema: serverschema.New()})
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = svc.Close(t.Context()) }()
			ids <- database.TenantID(svc.DB)
		})
	}
	workers.Wait()
	close(ids)
	id := <-ids
	if id == "" || id != <-ids {
		t.Fatal("openers did not agree on one installation")
	}
	verifyMarkers(t, id, []string{filepath.Join(cfg.Storage.BlobsRoot, ".grasp-tenant"), filepath.Join(cfg.SandboxBackup.LocalDir, ".grasp-tenant")})
}

// Simulate the first node losing its connection after publication. A second
// opener takes the released lock and commits before the first sees its error.
func TestInstallationRollbackChecksForTakeover(t *testing.T) {
	cfg := installConfig(t, config.DatabaseDriverSQLite)
	injected := errors.New("lost connection during bootstrap")
	var adopted string
	seed := func(db *gorm.DB) error {
		if err := serverschema.SeedInstallation(db); err != nil {
			return err
		}
		return db.Callback().Update().Before("gorm:update").Register("storage_test:takeover", func(tx *gorm.DB) {
			if tx.Statement.Table != "grasp_bootstrap" {
				return
			}
			if err := tx.Session(&gorm.Session{NewDB: true}).Exec("ROLLBACK").Error; err != nil {
				t.Fatal(err)
			}
			peer, err := storage.New(t.Context(), cfg, storage.Options{Schema: serverschema.New()})
			if err != nil {
				t.Fatal(err)
			}
			adopted = database.TenantID(peer.DB)
			_ = peer.Close(t.Context())
			_ = tx.AddError(injected)
		})
	}
	opts := storage.Options{Schema: database.NewSchema(serverschema.ProductID, serverschema.Tables(), seed, serverschema.TenantID)}
	svc, err := storage.New(t.Context(), cfg, opts)
	if svc != nil {
		_ = svc.Close(t.Context())
	}
	if adopted == "" || !errors.Is(err, injected) {
		t.Fatalf("missing takeover: %v", err)
	}
	markers := []string{filepath.Join(cfg.Storage.BlobsRoot, ".grasp-tenant"), filepath.Join(cfg.SandboxBackup.LocalDir, ".grasp-tenant")}
	verifyMarkers(t, adopted, markers)
	assertInstallResumes(t, cfg, adopted, markers)
}

func TestInterruptedVolumeStaging(t *testing.T) {
	cfg := installConfig(t, config.DatabaseDriverSQLite)
	id, markers := failFinalUpdate(t, cfg)
	// Freeze the on-disk convention independently of the writer. Simulate a
	// crash during the first write and after linking the second volume.
	stage := func(dir, owner, nonce string) string {
		return filepath.Join(dir, fmt.Sprintf(".tenant-%s-%x", nonce, sha256.Sum256([]byte(owner+"/"+nonce))))
	}
	partial := stage(cfg.Storage.BlobsRoot, id, "first")
	published := stage(cfg.SandboxBackup.LocalDir, id, "second")
	for path, data := range map[string]string{
		filepath.Join(cfg.Storage.BlobsRoot, ".tenant-orphan"): id,
		stage(cfg.Storage.BlobsRoot, "another", "first"):       id,
		partial: "!foreign",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if svc, err := storage.New(t.Context(), cfg, storage.Options{Schema: serverschema.New()}); err == nil {
			_ = svc.Close(t.Context())
			t.Fatalf("adopted unrelated file %s", path)
		}
		verifyMarkers(t, data, []string{path})
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(partial, []byte(id[:3]), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(published, []byte(id), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(published, markers[1]); err != nil {
		t.Fatal(err)
	}
	assertInstallResumes(t, cfg, id, markers)
	for _, path := range []string{partial, published} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("temporary file left at %s: %v", path, err)
		}
	}
}
