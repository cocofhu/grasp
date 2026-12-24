package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/internal/plugintest"
)

func TestCompiledQueueWakeups(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GRASP_REDIS_URL", "invalid")
	cfg := &config.Config{}
	cfg.Database = databasetest.SQLite(filepath.Join(root, "installation.db"))
	cfg.Storage.S3 = databasetest.S3Server(t)
	cfg.Sandbox.SSHKeyPath = objecttest.SSHKey(t)

	var options serviceInputs
	options.Storage.Schema = serverschema.New()
	selected := plugintest.Selected("redis")
	want := "GRASP_REDIS_URL requires the redis plugin"
	if selected {
		want = "invalid GRASP_REDIS_URL"
	}
	if _, release, err := openServices(t.Context(), cfg, options); err == nil || release != nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("configured Redis in selected product (selected=%v): %v", selected, err)
	}
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" || !selected {
		return
	}
	t.Setenv("GRASP_REDIS_URL", "redis://"+addr)
	services, release, err := openServices(t.Context(), cfg, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := release(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	events, unsubscribe := services.Conversation.Queues.Watch("compiled-queue")
	defer unsubscribe()
	if events == nil {
		t.Fatal("queue did not receive Redis notifications")
	}
}
