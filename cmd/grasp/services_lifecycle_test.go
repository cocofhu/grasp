package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
)

func TestCompiledServiceShutdownClosesDatabase(t *testing.T) {
	useTestRedis(t)
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Database = databasetest.SQLite(filepath.Join(root, "installation.db"))
	cfg.Storage.S3 = databasetest.S3Server(t)
	cfg.Sandbox.SSHKeyPath = objecttest.SSHKey(t)

	var options serviceInputs
	options.Storage.Schema = serverschema.New()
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
