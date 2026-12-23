package main

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/featurewire"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/internal/serverschema"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

// Exercise the generated server root in the physically pruned product as well
// as the full build. A headless build must not depend on a Web output field.
func TestCompiledRuntimeBindings(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(root, "installation.db")
	cfg.Storage.BlobsRoot = filepath.Join(root, "files")
	cfg.Engine.ProfilesRoot = filepath.Join(root, "profiles")
	cfg.Server.FrameAncestors = "https://frame.example.test invalid"
	var options serviceInputs
	options.Storage.Schema = serverschema.New()
	services, release, err := openServices(t.Context(), cfg, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := release(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	host := registry.NewConfiguredHost(cfg.DecodePlugin)
	components, err := loadRuntime(host, featurewire.Bootstrap{Context: t.Context(), Config: cfg, CurrentConfig: func() *config.Config { return cfg }}, services)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := host.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	components.AgentLoop.StartLogins(t.Context())
	h := &handlers.Handlers{}
	if components.Http.Router(h) == nil {
		t.Fatal("no HTTP router")
	}
	var want []string
	if plugintest.Selected("web") {
		want = []string{"https://frame.example.test"}
	}
	if !slices.Equal(h.WorkspaceFrameAncestors(), want) {
		t.Fatalf("web embedding policy: %v, want %v", h.FrameAncestors, want)
	}
	if err := host.Start(t.Context()); err == nil {
		t.Fatal("runtime started twice")
	}
}
