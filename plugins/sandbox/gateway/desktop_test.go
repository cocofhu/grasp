package gateway

import (
	"testing"

	"github.com/cocofhu/grasp/link"
)

func TestDesktopStreamRequiresCurrentPoolInstanceAndLaunch(t *testing.T) {
	g, guest, _ := runnerFixture(t)
	m := &Manager{gw: g}
	ctx := t.Context()
	id := qualifiedGatewayID(g.id, guest.Instance)
	binding, err := m.Desktop(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	g.bridge.mu.Lock()
	listeners := len(g.bridge.listeners)
	g.bridge.mu.Unlock()
	if listeners != 0 {
		t.Fatal("desktop discovery created a listener")
	}
	old := guest
	old.Generation = "retired"
	for _, tc := range []struct{ id, binding string }{
		{id, ""},
		{id, old.Binding()},
		{qualifiedGatewayID("other", guest.Instance), binding},
		{qualifiedGatewayID(g.id, "other"), binding},
	} {
		if stream, err := m.OpenBrowser(ctx, tc.id, tc.binding); err == nil {
			_ = stream.Close()
			t.Fatal("accepted a mismatched browser launch")
		}
		if stream, err := m.OpenDesktop(ctx, tc.id, tc.binding); err == nil {
			_ = stream.Close()
			t.Fatal("accepted a mismatched desktop launch")
		}
	}
	stream, err := m.OpenDesktop(ctx, id, binding)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceReply(t, stream, link.Target{Service: link.Desktop})
	browser, err := m.OpenBrowser(ctx, id, binding)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceReply(t, browser, link.Target{Service: link.Browser})
	g.bridge.observe(g.bridge.begin(), guest.Instance, "")
	if _, err := m.OpenBrowser(ctx, id, binding); err == nil {
		t.Fatal("opened a retired browser stream")
	}
	if _, err := m.OpenDesktop(ctx, id, binding); err == nil {
		t.Fatal("opened a retired desktop stream")
	}
}
