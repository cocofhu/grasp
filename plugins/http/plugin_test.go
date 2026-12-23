package httpplugin

import (
	"testing"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/http/mount"
)

func TestPageHarnessOwnership(t *testing.T) {
	harness := mount.PageHarness{Head: func(bool) string { return "<script></script>" }, Script: []byte("app()")}
	for range 2 {
		http, err := registry.Register(registry.NewHost(), "http", Inputs{}, Register)
		if err != nil {
			t.Fatal(err)
		}
		if err := http.InstallPageHarness(mount.PageHarness{}); err == nil {
			t.Fatal("accepted empty harness")
		}
		if err := http.InstallPageHarness(harness); err != nil {
			t.Fatal(err)
		}
		if err := http.InstallPageHarness(harness); err == nil {
			t.Fatal("registered twice")
		}
	}
}

func TestWebDeliveryWithoutFrameAncestors(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		server, err := registry.Register(registry.NewHost(), "http", Inputs{}, Register)
		if err != nil {
			t.Fatal(err)
		}
		if server.Handlers.MCP != nil {
			t.Fatal("standalone router published a missing MCP transport")
		}
		if enabled {
			server.InstallWeb(nil)
		}
		server.Router()
		if server.Handlers.WebEnabled != enabled {
			t.Fatalf("Web delivery = %t, want %t", server.Handlers.WebEnabled, enabled)
		}
	}
}
