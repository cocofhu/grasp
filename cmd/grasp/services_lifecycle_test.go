package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/serverschema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestCompiledServiceShutdownClosesDatabase(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(root, "installation.db")
	cfg.Storage.BlobsRoot = filepath.Join(root, "files")
	cfg.Engine.ProfilesRoot = filepath.Join(root, "profiles")
	var options serviceInputs
	options.Storage.Schema = database.NewSchema(serverschema.Tables(), serverschema.SeedInstallation, serverschema.TenantID)
	components, release, err := openServices(t.Context(), cfg, options)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := components.Storage.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.PingContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := release(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err := pool.PingContext(t.Context()); err == nil {
		t.Fatal("pool survived component teardown")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, release, err := openServices(cancelled, cfg, options); err == nil || release != nil {
		t.Fatal("cancelled assembly returned a service")
	}
}
