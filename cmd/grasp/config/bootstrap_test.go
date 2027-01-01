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
	if err := decode([]byte("plugins: {ssh-gateway: {admins_only: true}}"), cfg); err != nil {
		t.Fatal(err)
	}
	adminsOnly := func() bool {
		var policy struct {
			AdminsOnly bool `yaml:"admins_only"`
		}
		if err := cfg.DecodeCurrentPlugin("ssh-gateway", &policy); err != nil {
			t.Fatal(err)
		}
		return policy.AdminsOnly
	}
	boot := NewBootstrap(t.Context(), cfg)
	if boot.ConcurrentTurns() != 19 || boot.Agent.GitHubOAuthClientID() != "boot" || boot.Sandbox.MCPAdvertise.URL() != "http://boot" || !adminsOnly() {
		t.Fatal("missing startup defaults before the first live snapshot")
	}
	live := &Config{}
	live.Server.MCPAdvertise = " https://live/// "
	live.GitHub.OAuthClientID = " live "
	live.Auth.SessionTTL = "1h"
	live.Server.TrustedProxies = []string{}
	StoreConfig(live)
	if boot.ConcurrentTurns() != 0 || boot.Agent.GitHubOAuthClientID() != "live" || boot.Sandbox.MCPAdvertise.URL() != "https://live" || adminsOnly() || boot.Identity().Auth.SessionTTLDuration() != time.Hour {
		t.Fatal("the dynamic providers did not follow reload")
	}
	if boot.Storage.Storage.S3.Bucket != "files" || boot.Sandbox.BackupKeep != 3 || !slices.Equal(boot.TrustedProxies, []string{"127.0.0.1", "::1"}) {
		t.Fatal("a live update replaced an immutable startup setting")
	}
	if proxy := NewBootstrap(t.Context(), live).TrustedProxies; proxy == nil || len(proxy) != 0 {
		t.Fatal("lost explicit empty list of trusted proxies")
	}
}
