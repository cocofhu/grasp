package desktopbrowser

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/desktop-browser/browser"
	"github.com/cocofhu/grasp/plugins/desktop-browser/settings"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestDesktopStartAndManualStop(t *testing.T) {
	var display previewapi.Desktop
	in := Inputs{Manager: func() *gateway.Manager { return &gateway.Manager{} }, Bind: func(d previewapi.Desktop) (func(), error) {
		if display != nil {
			return nil, errors.New("duplicate display")
		}
		display = d
		return func() { display = nil }, nil
	}}
	host := registry.NewConfiguredHost(func(name string, v any) error {
		if name != "desktop-browser" {
			t.Fatalf("settings owner %s", name)
		}
		v.(*settings.Config).MaxTabs = 5
		return nil
	})
	out, err := registry.Register(host, "desktop-browser", in, Register)
	if err != nil || out.Browser.Active() {
		t.Fatalf("registration: %v", err)
	}
	if err := host.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Stop(context.WithoutCancel(t.Context())) })
	service := out.Browser()
	if service == nil || display != service || service.Stats().MaxTabs != 5 {
		t.Fatal("viewer and Preview must share the configured service")
	}
	// A rejected display must not leave a sweeper running.
	synctest.Test(t, func(t *testing.T) {
		other := registry.NewHost()
		second, err := registry.Register(other, "desktop-browser", in, Register)
		if err != nil {
			t.Fatal(err)
		}
		if err := other.Start(t.Context()); err == nil || second.Browser.Active() {
			t.Fatal("duplicate display acquired")
		}
	})
	for range 2 {
		if err := host.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if display != nil || out.Browser.Active() {
		t.Fatal("desktop still bound after stop")
	}
	if _, err := service.OpenInSandbox(t.Context(), browser.Viewer{SandboxID: 1, Name: "sb", User: "alice"}, func(context.Context, browser.Viewer) bool { return true }, "about:blank"); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped desktop accepted work: %v", err)
	}
}

func TestDesktopNeedsOpenManager(t *testing.T) {
	host := registry.NewHost()
	out, err := registry.Register(host, "desktop-browser", Inputs{Manager: func() *gateway.Manager { return nil }}, Register)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start(t.Context()); err == nil || out.Browser.Active() {
		t.Fatal("desktop started without sandbox manager")
	}
}
