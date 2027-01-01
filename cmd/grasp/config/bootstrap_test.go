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
	cfg := &Config{}
	cfg.Server.MCPAdvertise = "http://boot/"
	cfg.GitHub.OAuthClientID = "boot"
	cfg.Storage.S3.Bucket = "files"

	cfg.SandboxBackup.Keep = 3
	if err := decode([]byte("plugins: {ssh-gateway: {admins_only: true}}"), cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Auth.SessionTTL = "1h"
	var policy struct {
		AdminsOnly bool `yaml:"admins_only"`
	}
	if err := cfg.DecodePlugin("ssh-gateway", &policy); err != nil {
		t.Fatal(err)
	}
	boot := NewBootstrap(t.Context(), cfg)
	if boot.Agent.GitHubOAuthClientID() != "boot" || boot.Sandbox.MCPAdvertise.URL() != "http://boot" || !policy.AdminsOnly || boot.Identity().Auth.SessionTTLDuration() != time.Hour {
		t.Fatal("missing plugin startup settings")
	}
	if boot.Storage.Storage.S3.Bucket != "files" || boot.Sandbox.BackupKeep != 3 || !slices.Equal(boot.TrustedProxies, []string{"127.0.0.1", "::1"}) {
		t.Fatal("missing storage or network settings")
	}
	cfg.Server.TrustedProxies = []string{}
	if proxy := NewBootstrap(t.Context(), cfg).TrustedProxies; proxy == nil || len(proxy) != 0 {
		t.Fatal("lost explicit empty list of trusted proxies")
	}
}
