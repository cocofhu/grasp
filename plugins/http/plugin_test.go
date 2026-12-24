package httpplugin

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/http/handlers"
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
			if err := server.InstallWeb(nil); err != nil {
				t.Fatal(err)
			}
			if err := server.InstallWeb([]string{"unexpected"}); err == nil {
				t.Fatal("installed Web twice")
			}
		}
		if err := server.Connect(Bindings{}); err != nil {
			t.Fatal(err)
		}
		if server.Handlers.WebEnabled != enabled {
			t.Fatalf("Web delivery = %t, want %t", server.Handlers.WebEnabled, enabled)
		}
	}
}

func TestHTTPStagesSealContributions(t *testing.T) {
	server, err := registry.Register(registry.NewHost(), "http", Inputs{}, Register)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := server.Router(handlers.Runtime{}); err == nil || !strings.Contains(err.Error(), "features not connected") || r != nil {
		t.Fatal("published before feature connection")
	}
	if err := server.Connect(Bindings{}); err != nil {
		t.Fatal(err)
	}
	if err := server.Connect(Bindings{}); err == nil {
		t.Fatal("connected twice")
	}
	harness := mount.PageHarness{Head: func(bool) string { return "<script></script>" }, Script: []byte("app()")}
	if err := server.InstallPageHarness(harness); err == nil || server.Handlers.PageHarness != nil {
		t.Fatal("installed late page harness")
	}
	if err := server.InstallWeb(nil); err == nil || server.Handlers.WebEnabled {
		t.Fatal("installed late Web")
	}
}
