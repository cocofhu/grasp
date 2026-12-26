package mcp

import (
	"context"
	"regexp"
	"strings"
	"testing"

	preview "github.com/cocofhu/grasp/plugins/agent-loop/preview"
	previewsettings "github.com/cocofhu/grasp/plugins/agent-loop/preview/settings"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	sandboxsettings "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

var validTicket = regexp.MustCompile(`^[0-9a-f]{32}$`)

type connFakePreviewOps struct {
	fakePreviewOps
	conns map[string]struct {
		id    string
		known bool
	}
	direct bool
}

func (f *connFakePreviewOps) DirectPreview(_ string) bool { return f.direct }

func (f *connFakePreviewOps) PreviewAddresses(sandboxName string) previewtypes.Addresses {
	if c, ok := f.conns[sandboxName]; ok {
		return f.policy.Addresses(c.id, c.known)
	}
	return f.policy.Addresses("", false)
}

func TestPreviewExposeSubdomainLifecycleAndReuse(t *testing.T) {
	pol, _, err := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Production:      true,
		Connections: []sandboxsettings.PreviewConnection{
			{ConnID: ""},
			{ConnID: "e2b", BaseURL: "https://e2b.other-site.com"},
		},
	})
	if err != nil {
		t.Fatalf("NewPolicy: %v", err)
	}

	h := newToolHost(&memStore{})
	ops := &connFakePreviewOps{
		fakePreviewOps: fakePreviewOps{name: "sb-e2b", ok: true, healthy: true, up: "http://127.0.0.1:43210"},
		direct:         true,
		conns: map[string]struct {
			id    string
			known bool
		}{
			"sb-e2b":     {id: "e2b", known: true},
			"sb-e2b-new": {id: "e2b", known: true},
			"sb-direct":  {id: "", known: true},
		},
	}
	h.SetPreviewSandboxOps(ops)
	ops.policy = pol
	tok := grantScope(h, "r1")
	h.SetActiveSession("r1", capsPreview)

	// 1. First set_preview mints a 32-hex subdomain key.
	resp := callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":5173,"label":"App"}}}`)
	if previewResultIsError(resp) {
		t.Fatalf("set_preview failed: %s", previewResultText(t, resp))
	}
	p1 := activePreviewOrFail(t, h, "r1")
	if p1.ExposeStrategy != previewsettings.StrategySubdomain || !validTicket.MatchString(p1.ExposeKey) {
		t.Fatalf("unexpected expose binding: %+v", p1)
	}
	wantURL := "https://" + p1.ExposeKey + ".e2b.other-site.com/"
	if p1.DirectURL != wantURL {
		t.Fatalf("DirectURL = %q, want %q", p1.DirectURL, wantURL)
	}
	if got, ok := h.PreviewByExposeKey(p1.ExposeKey); !ok || got.SessionID != "r1" || got.DirectURL != wantURL {
		t.Fatalf("PreviewByExposeKey failed: ok=%v got=%+v", ok, got)
	}

	// 2. Re-registering same sandbox + same port reuses the existing key (Live reload stability).
	callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":5173,"path":"/shop/a%2Fb?tag=x&tag=y","label":"App v2"}}}`)
	p2 := activePreviewOrFail(t, h, "r1")
	if p2.ExposeKey != p1.ExposeKey {
		t.Fatalf("expected key reuse on same sandbox+port, got %q != %q", p2.ExposeKey, p1.ExposeKey)
	}

	if p2.ProxyURL != "/preview/r1/5173/shop/a%2Fb?tag=x&tag=y" || p2.DirectURL != wantURL+"shop/a%2Fb?tag=x&tag=y" {
		t.Fatalf("updated entry not reflected in both URLs: %+v", p2)
	}

	// 3. Changing port mints a fresh key and invalidates the old key.
	callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":8080,"label":"API"}}}`)
	p3 := activePreviewOrFail(t, h, "r1")
	if p3.ExposeKey == p1.ExposeKey || !validTicket.MatchString(p3.ExposeKey) {
		t.Fatalf("expected rotated key on port change, got %q", p3.ExposeKey)
	}
	if _, ok := h.PreviewByExposeKey(p1.ExposeKey); ok {
		t.Fatal("old key must not remain resolvable after port change")
	}

	// 4. Changing sandbox mints a fresh key.
	ops.name = "sb-e2b-new"
	callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":8080,"label":"API"}}}`)
	p4 := activePreviewOrFail(t, h, "r1")
	if p4.ExposeKey == p3.ExposeKey {
		t.Fatal("expected rotated key on sandbox change")
	}

	// 5. Updating base_url recomputes DirectURL with the existing key without migration.
	polNewBase, _, err := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Production:      true,
		Connections: []sandboxsettings.PreviewConnection{
			{ConnID: ""},
			{ConnID: "e2b", BaseURL: "https://moved.third-site.com"},
		},
	})
	if err != nil {
		t.Fatalf("NewPolicy moved: %v", err)
	}
	ops.policy = polNewBase
	pMoved := activePreviewOrFail(t, h, "r1")
	if pMoved.DirectURL != "https://"+p4.ExposeKey+".moved.third-site.com/" {
		t.Fatalf("DirectURL after base_url change = %q", pMoved.DirectURL)
	}

	// 6. Switching strategy to none fails closed.
	polNone, _, _ := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Connections:     []sandboxsettings.PreviewConnection{{ConnID: "e2b", Strategy: previewsettings.StrategyNone}},
	})
	ops.policy = polNone
	if pClosed := activePreviewOrFail(t, h, "r1"); pClosed.DirectURL != "" {
		t.Fatalf("expected empty DirectURL after strategy switch to none, got %q", pClosed.DirectURL)
	}
}

func TestPreviewExposureRequiresMatchingRegistration(t *testing.T) {
	pol, _, err := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Production:      true,
		Connections: []sandboxsettings.PreviewConnection{
			{ConnID: ""},
			{ConnID: "e2b", BaseURL: "https://e2b.other-site.com"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := newToolHost(&memStore{})
	ops := &connFakePreviewOps{
		fakePreviewOps: fakePreviewOps{name: "sb-direct", ok: true, healthy: true, up: "http://10.0.0.5:18080"},
		direct:         true,
		conns: map[string]struct {
			id    string
			known bool
		}{
			"sb-direct":  {id: "", known: true},
			"sb-e2b":     {id: "e2b", known: true},
			"sb-unknown": {id: "removed", known: false},
		},
	}
	h.SetPreviewSandboxOps(ops)
	ops.policy = pol

	// A direct connection alone must not expose an unbound registration.
	h.replacePreviewMem(PreviewPort{
		SessionID: "r-dir", Kind: PreviewKindPort, Port: 5173,
		SandboxName: "sb-direct", Healthy: true,
	})
	if got := activePreviewOrFail(t, h, "r-dir"); got.DirectURL != "" {
		t.Fatalf("unbound direct row DirectURL = %q", got.DirectURL)
	}

	h.replacePreviewMem(PreviewPort{
		SessionID: "authorized", Kind: PreviewKindPort, Port: 5173,
		SandboxName: "sb-direct", Healthy: true,
		ExposeStrategy: "direct", Mode: PreviewModeDirect, DirectURL: "http://stale.invalid/",
	})
	if got := activePreviewOrFail(t, h, "authorized"); got.DirectURL != "" {
		t.Fatalf("stale registration exposed a server-local upstream: %q", got.DirectURL)
	}
	ops.direct = false
	if got := activePreviewOrFail(t, h, "authorized"); got.DirectURL != "" || got.Mode == PreviewModeDirect {
		t.Fatalf("access survived revocation: %+v", got)
	}
	ops.direct = true

	// Rows bound under another strategy stay closed after the connection
	// switches to direct, until set_preview registers them again.
	for i, stored := range []struct{ Strategy, Key string }{
		{Strategy: previewsettings.StrategyNone},
		{Strategy: previewsettings.StrategySubdomain, Key: strings.Repeat("a", 32)},
	} {
		sessionID := "r-switched-" + stored.Strategy
		h.replacePreviewMem(PreviewPort{
			SessionID: sessionID, Kind: PreviewKindPort, Port: 5174 + i,
			SandboxName: "sb-direct", Healthy: true,
			ExposeStrategy: stored.Strategy, ExposeKey: stored.Key, DirectURL: "http://stale.invalid/",
		})
		if got := activePreviewOrFail(t, h, sessionID); got.DirectURL != "" {
			t.Fatalf("%s row exposed after switching to direct: %q", stored.Strategy, got.DirectURL)
		}
	}

	// Subdomain registrations require the key returned at bind time.
	h.replacePreviewMem(PreviewPort{
		SessionID: "r-e2b-incomplete", ExposeStrategy: previewsettings.StrategySubdomain, Kind: PreviewKindPort, Port: 5173,
		SandboxName: "sb-e2b", Healthy: true,
	})
	if got := activePreviewOrFail(t, h, "r-e2b-incomplete"); got.DirectURL != "" {
		t.Fatalf("subdomain registration without key must not lazy-bind, got %q", got.DirectURL)
	}

	// Unknown connection fails closed to none.
	h.replacePreviewMem(PreviewPort{
		SessionID: "r-unk", ExposeStrategy: "direct", Kind: PreviewKindPort, Port: 5173,
		SandboxName: "sb-unknown", Healthy: true,
	})
	if got := activePreviewOrFail(t, h, "r-unk"); got.DirectURL != "" {
		t.Fatalf("unknown connection must fail closed, got %q", got.DirectURL)
	}
}

func TestPreviewExposeBindDegradesToNoneWithNote(t *testing.T) {
	// Verify that a failing Bind degrades to none with a Note instead of failing set_preview.
	h := newToolHost(&memStore{})
	ops := &connFakePreviewOps{
		fakePreviewOps: fakePreviewOps{name: "sb", ok: true, healthy: true, up: "http://127.0.0.1:43210"},
		direct:         true,
		conns: map[string]struct {
			id    string
			known bool
		}{"sb": {id: "", known: true}},
	}
	h.SetPreviewSandboxOps(ops)

	// Use canceled context to force SubdomainExposer.Bind to fail cleanly.
	pol, _, err := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "http://grasp.example.com",
		Connections:     []sandboxsettings.PreviewConnection{{ConnID: "", BaseURL: "http://sub.other.test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ops.policy = pol

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	reg, err := h.savePreviewPort(canceled, ops, PreviewPort{SessionID: "r1", SandboxName: "sb", Port: 5173, Label: "App", KeepalivePID: 123}, "/")
	if err != nil {
		t.Fatalf("savePreviewPort must degrade instead of failing: %v", err)
	}
	if reg.PublicURL != "" || reg.ProxyURL != "/preview/r1/5173/" || !strings.Contains(reg.Note, "path proxy") {
		t.Fatalf("expected degraded registration with note, got %+v", reg)
	}
	p := activePreviewOrFail(t, h, "r1")
	if p.ExposeStrategy != previewsettings.StrategyNone || p.DirectURL != "" {
		t.Fatalf("expected stored strategy none, got %+v", p)
	}
}
