package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/internal/plugintest"
)

func useTestRedis(t *testing.T) {
	t.Helper()
	t.Setenv("GRASP_REDIS_URL", "redis://"+miniredis.RunT(t).Addr())
}

func TestCompiledQueueWakeups(t *testing.T) {
	root := t.TempDir()

	cfg := &config.Config{}
	cfg.Database = databasetest.SQLite(filepath.Join(root, "installation.db"))
	cfg.Storage.S3 = databasetest.S3Server(t)
	cfg.Sandbox.SSHKeyPath = objecttest.SSHKey(t)

	var options serviceInputs
	options.Storage.Schema = serverschema.New()
	selected := plugintest.Selected("redis")
	for _, bad := range []struct{ url, want string }{
		{"", "GRASP_REDIS_URL is required"},
		{"invalid", "invalid GRASP_REDIS_URL"},
		{"redis://127.0.0.1:1", "cannot connect to Redis"},
	} {
		t.Setenv("GRASP_REDIS_URL", bad.url)
		if _, release, err := openServices(t.Context(), cfg, options); err == nil || release != nil || !strings.Contains(err.Error(), bad.want) {
			t.Fatalf("expected %s, selected=%v: %v", bad.want, selected, err)
		}
	}
	if url := databasetest.RedisURL(); url != "" {
		t.Setenv("GRASP_REDIS_URL", url)
	} else {
		useTestRedis(t)
	}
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
	if (events != nil) != selected {
		t.Fatal("queue did not receive Redis notifications")
	}
}
