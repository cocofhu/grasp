package main

import (
	"context"
	"crypto/rand"
	"sandbox-gateway/internal/config"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/link"
)

func TestRunnerProbeTracksLiveConnections(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var active atomic.Int32
	if err := healthListener(ctx, "id", &active); err != nil {
		t.Fatal(err)
	}
	if err := probeRunner("id"); err == nil {
		t.Fatal("disconnected peer is healthy")
	}
	active.Add(1)
	if err := probeRunner("id"); err != nil {
		t.Fatal(err)
	}
	if err := healthListener(ctx, "id", &active); err == nil {
		t.Fatal("duplicate probe")
	}
	active.Add(-1)
	if err := probeRunner("id"); err == nil {
		t.Fatal("formerly connected peer is healthy")
	}
}

func TestRunnerConfig(t *testing.T) {
	t.Setenv(link.PoolEnv, "east")
	cfg := config.Default()
	t.Setenv(link.ServersEnv, "https://server.test")
	if _, err := runnerConfig(cfg); err == nil {
		t.Fatal("no key accepted")
	}
	cfg.Auth.APIKeys = []string{rand.Text() + rand.Text()}
	if pool, err := runnerConfig(cfg); err != nil || pool.ID != "east" {
		t.Fatal(err)
	}
	t.Setenv(link.ServersEnv, "http://server.test")
	if _, err := runnerConfig(cfg); err == nil {
		t.Fatal("plain text accepted")
	}
}
