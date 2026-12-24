package config

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestBootstrapScopes(t *testing.T) {
	// The context is the only value shared with every plugin.
	spec := reflect.TypeFor[Bootstrap]()
	for field := range spec.Fields() {
		if field.Name != "Context" && field.Tag.Get("plugin") == "" {
			t.Errorf("unscoped bootstrap configuration: %s", field.Name)
		}
	}
}

func TestBootstrapSnapshots(t *testing.T) {
	defer StoreConfig(GetConfig())
	StoreConfig(nil)
	cfg := &Config{}
	cfg.Server.MCPAdvertise = "http://boot/"
	cfg.GitHub.OAuthClientID = "boot"
	cfg.Storage.S3.Bucket = "files"
	cfg.Engine.MaxConcurrentTurns = 19
	cfg.SandboxBackup.Keep = 3
	cfg.SSHGateway.AdminsOnly = true
	boot := NewBootstrap(t.Context(), cfg)
	if boot.Agent.GitHubOAuthClientID() != "boot" || boot.Sandbox.MCPAdvertise.URL() != "http://boot" || !boot.Identity().AdminsOnly {
		t.Fatal("missing startup defaults before the first live snapshot")
	}
	live := &Config{}
	live.Server.MCPAdvertise = " https://live/// "
	live.GitHub.OAuthClientID = " live "
	live.Auth.SessionTTL = "1h"
	live.Server.TrustedProxies = []string{}
	StoreConfig(live)
	if boot.Agent.GitHubOAuthClientID() != "live" || boot.Sandbox.MCPAdvertise.URL() != "https://live" || boot.Identity().AdminsOnly || boot.Identity().Auth.SessionTTLDuration() != time.Hour {
		t.Fatal("the dynamic providers did not follow reload")
	}
	if boot.Storage.Storage.S3.Bucket != "files" || boot.ConcurrentTurns != 19 || boot.Sandbox.BackupKeep != 3 || !slices.Equal(boot.TrustedProxies, []string{"127.0.0.1", "::1"}) {
		t.Fatal("a live update replaced an immutable startup setting")
	}
	if proxy := NewBootstrap(t.Context(), live).TrustedProxies; proxy == nil || len(proxy) != 0 {
		t.Fatal("lost explicit empty list of trusted proxies")
	}
}
