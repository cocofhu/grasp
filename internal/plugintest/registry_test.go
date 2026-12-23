package plugintest

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
)

func TestPrivateConfigDuringAssembly(t *testing.T) {
	out, runtime := projectOutputs(databasetest.TemporarySQLite(t), capabilities{})
	for _, tc := range []struct {
		settings string
		invalid  bool
	}{
		{"cleanup_interval: 2m", false},
		{"cleanup_interval: 0s", true},
		{"cleanp_interval: 5s", true},
	} {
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
			if _, published := attachments.Provider.Get(h); published {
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
	h := Host(t, databasetest.TemporarySQLite(t))
	files, hasFiles := attachments.Provider.Get(h)
	if hasFiles != Selected("artifact") || hasFiles && (files.Reads == nil || files.Delivery == nil || files.Service == nil) {
		t.Fatal("inconsistent artifact capability")
	}
	hooks, hasHooks := capture.Observers.Get(h)
	if hasHooks != Selected("workspace-changes") || hasHooks && (hooks.Bind == nil || hooks.Retire == nil || hooks.Reader == nil) {
		t.Fatal("inconsistent observers")
	}
	refs, hasRefs := chatref.ReferenceProvider.Get(h)
	if hasRefs != Selected("reference") || hasRefs && refs == nil {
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
