package plugintest

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
)

func TestPrivateConfigDuringAssembly(t *testing.T) {
	for _, tc := range []struct {
		settings string
		invalid  bool
	}{
		{"cleanup_interval: 2m", false},
		{"cleanup_interval: 0s", true},
		{"cleanp_interval: 5s", true},
	} {
		out, runtime := projectOutputs(databasetest.TemporarySQLite(t), capabilities{})
		var cfg config.Config
		if err := yaml.Unmarshal([]byte("plugins:\n  workspace-changes:\n    "+tc.settings+"\n"), &cfg); err != nil {
			t.Fatal(err)
		}
		h := registry.NewConfiguredHost(cfg.DecodePlugin)
		err := loadFeatures(h, config.NewBootstrap(t.Context(), &cfg), out, runtime)
		if tc.invalid && Selected("workspace-changes") {
			if err == nil || !strings.Contains(err.Error(), "workspace-changes") {
				t.Fatalf("%s: %v", tc.settings, err)
			}
			if !reflect.ValueOf(*runtime.bindings).IsZero() {
				t.Fatal("partial outputs reached the host")
			}
			if err := h.Start(t.Context()); err == nil {
				t.Fatal("started after config error")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := h.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSelectedOutputsReachTheirConsumers(t *testing.T) {
	h := Assemble(t, databasetest.TemporarySQLite(t))
	files, hasFiles := h.Artifacts, h.Artifacts != nil
	if hasFiles != Selected("artifact") || hasFiles && (files.Reads == nil || files.Delivery == nil || files.BindWorkspace == nil || files.Service == nil) {
		t.Fatal("inconsistent artifact capability")
	}
	hooks, hasHooks := h.Changes, h.Changes != nil
	if hasHooks != Selected("workspace-changes") || hasHooks && (hooks.Bind == nil || hooks.Archive == nil || hooks.Retire == nil || hooks.Reader == nil) {
		t.Fatal("inconsistent observers")
	}
	if (h.References != nil) != Selected("reference") {
		t.Fatal("inconsistent references")
	}
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestFeatureStoragePing(t *testing.T) {
	out, _ := projectOutputs(databasetest.TemporarySQLite(t), capabilities{})
	if err := out.Storage.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
}
