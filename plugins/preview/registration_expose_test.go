package preview

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/preview/settings"
	sandbox "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

var validTicket = regexp.MustCompile(`^[0-9a-f]{32}$`)

func TestPreviewExposeSubdomainLifecycleAndReuse(t *testing.T) {
	pol, _, err := NewPolicy(settings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Production:      true,
		Connections: []sandbox.PreviewConnection{
			{ConnID: ""},
			{ConnID: "e2b", BaseURL: "https://e2b.other-site.com"},
		},
	})
	if err != nil {
		t.Fatalf("NewPolicy: %v", err)
	}

	svc, ops := newRegistration(t)
	ops.name, ops.direct = "sb-e2b", true
	svc.opts.Policy = pol
	h, tok := previewHost(t, svc)
	register := func(port int, path, label string) previewtypes.PreviewPort {
		t.Helper()
		text, failed := invokePreview(t, h, tok, map[string]any{"port": port, "path": path, "label": label})
		if failed {
			t.Fatal(text)
		}
		return activePreviewOrFail(t, svc, "r1")
	}

	// The first registration mints a 32-hex subdomain key.
	p1 := register(5173, "", "App")
	if p1.ExposeStrategy != settings.StrategySubdomain || !validTicket.MatchString(p1.ExposeKey) {
		t.Fatalf("unexpected expose binding: %+v", p1)
	}
	wantURL := "https://" + p1.ExposeKey + ".e2b.other-site.com/"
	if p1.DirectURL != wantURL {
		t.Fatalf("DirectURL = %q, want %q", p1.DirectURL, wantURL)
	}
	if got, err := svc.PreviewByExposeKey(p1.ExposeKey); err != nil || got == nil || got.SessionID != "r1" || got.DirectURL != wantURL {
		t.Fatalf("PreviewByExposeKey failed: err=%v got=%+v", err, got)
	}

	// 2. Re-registering same sandbox + same port reuses the existing key (Live reload stability).
	p2 := register(5173, "/shop/a%2Fb?tag=x&tag=y", "App v2")
	if p2.ExposeKey != p1.ExposeKey {
		t.Fatalf("expected key reuse on same sandbox+port, got %q != %q", p2.ExposeKey, p1.ExposeKey)
	}

	if p2.ProxyURL != "/preview/r1/5173/shop/a%2Fb?tag=x&tag=y" || p2.DirectURL != wantURL+"shop/a%2Fb?tag=x&tag=y" {
		t.Fatalf("updated entry not reflected in both URLs: %+v", p2)
	}

	// 3. Changing port mints a fresh key and invalidates the old key.
	p3 := register(8080, "", "API")
	if p3.ExposeKey == p1.ExposeKey || !validTicket.MatchString(p3.ExposeKey) {
		t.Fatalf("expected rotated key on port change, got %q", p3.ExposeKey)
	}
	if got, err := svc.PreviewByExposeKey(p1.ExposeKey); err != nil || got != nil {
		t.Fatal("old key must not remain resolvable after port change")
	}

	// 4. Changing sandbox mints a fresh key.
	ops.name = "sb-e2b-new"
	p4 := register(8080, "", "API")
	if p4.ExposeKey == p3.ExposeKey {
		t.Fatal("expected rotated key on sandbox change")
	}

	// 5. Updating base_url recomputes DirectURL with the existing key without migration.
	polNewBase, _, err := NewPolicy(settings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Production:      true,
		Connections: []sandbox.PreviewConnection{
			{ConnID: ""},
			{ConnID: "e2b", BaseURL: "https://moved.third-site.com"},
		},
	})
	if err != nil {
		t.Fatalf("NewPolicy moved: %v", err)
	}
	svc.opts.Policy = polNewBase
	pMoved := activePreviewOrFail(t, svc, "r1")
	if pMoved.DirectURL != "https://"+p4.ExposeKey+".moved.third-site.com/" {
		t.Fatalf("DirectURL after base_url change = %q", pMoved.DirectURL)
	}

	// 6. Switching strategy to none fails closed.
	polNone, _, _ := NewPolicy(settings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Connections:     []sandbox.PreviewConnection{{ConnID: "e2b", Strategy: settings.StrategyNone}},
	})
	svc.opts.Policy = polNone
	if pClosed := activePreviewOrFail(t, svc, "r1"); pClosed.DirectURL != "" {
		t.Fatalf("expected empty DirectURL after strategy switch to none, got %q", pClosed.DirectURL)
	}
}

func TestPreviewExposureRequiresMatchingRegistration(t *testing.T) {
	pol, _, err := NewPolicy(settings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Production:      true,
		Connections: []sandbox.PreviewConnection{
			{ConnID: ""},
			{ConnID: "e2b", BaseURL: "https://e2b.other-site.com"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc, ops := newRegistration(t)
	ops.direct = true
	svc.opts.Policy = pol
	save := func(rec previewtypes.PreviewPort) {
		t.Helper()
		if err := svc.ReplacePreview(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
	}

	// A direct connection alone must not expose an unbound registration.
	save(previewtypes.PreviewPort{
		SessionID: "r-dir", Kind: previewtypes.PreviewPortKindPort, Port: 5173,
		SandboxName: "sb-direct", Healthy: true,
	})
	if got := activePreviewOrFail(t, svc, "r-dir"); got.DirectURL != "" {
		t.Fatalf("unbound direct row DirectURL = %q", got.DirectURL)
	}

	save(previewtypes.PreviewPort{
		SessionID: "authorized", Kind: previewtypes.PreviewPortKindPort, Port: 5173,
		SandboxName: "sb-direct", Healthy: true,
		ExposeStrategy: "direct", Mode: previewtypes.PreviewModeDirect, DirectURL: "http://stale.invalid/",
	})
	if got := activePreviewOrFail(t, svc, "authorized"); got.DirectURL != "" {
		t.Fatalf("stale registration exposed a server-local upstream: %q", got.DirectURL)
	}
	ops.direct = false
	if got := activePreviewOrFail(t, svc, "authorized"); got.DirectURL != "" || got.Mode == previewtypes.PreviewModeDirect {
		t.Fatalf("access survived revocation: %+v", got)
	}
	ops.direct = true

	// Rows bound under another strategy stay closed after the connection
	// switches to direct, until set_preview registers them again.
	for i, stored := range []struct{ Strategy, Key string }{
		{Strategy: settings.StrategyNone},
		{Strategy: settings.StrategySubdomain, Key: strings.Repeat("a", 32)},
	} {
		sessionID := "r-switched-" + stored.Strategy
		save(previewtypes.PreviewPort{
			SessionID: sessionID, Kind: previewtypes.PreviewPortKindPort, Port: 5174 + i,
			SandboxName: "sb-direct", Healthy: true,
			ExposeStrategy: stored.Strategy, ExposeKey: stored.Key, DirectURL: "http://stale.invalid/",
		})
		if got := activePreviewOrFail(t, svc, sessionID); got.DirectURL != "" {
			t.Fatalf("%s row exposed after switching to direct: %q", stored.Strategy, got.DirectURL)
		}
	}

	// Subdomain registrations require the key returned at bind time.
	save(previewtypes.PreviewPort{
		SessionID: "r-e2b-incomplete", ExposeStrategy: settings.StrategySubdomain, Kind: previewtypes.PreviewPortKindPort, Port: 5173,
		SandboxName: "sb-e2b", Healthy: true,
	})
	if got := activePreviewOrFail(t, svc, "r-e2b-incomplete"); got.DirectURL != "" {
		t.Fatalf("subdomain registration without key must not lazy-bind, got %q", got.DirectURL)
	}

	// Unknown connection fails closed to none.
	save(previewtypes.PreviewPort{
		SessionID: "r-unk", ExposeStrategy: "direct", Kind: previewtypes.PreviewPortKindPort, Port: 5173,
		SandboxName: "sb-unknown", Healthy: true,
	})
	if got := activePreviewOrFail(t, svc, "r-unk"); got.DirectURL != "" {
		t.Fatalf("unknown connection must fail closed, got %q", got.DirectURL)
	}
}

type failedExposer struct{ address.Exposer }

func (failedExposer) Bind(context.Context) (address.Binding, error) {
	return address.Binding{}, errors.New("cannot allocate origin")
}

func TestPreviewExposeBindDegradesToNoneWithNote(t *testing.T) {
	svc, ops := newRegistration(t)
	ops.direct = true
	pol, _, err := NewPolicy(settings.PolicyOptions{
		PublicAdvertise: "http://grasp.example.com",
		Connections:     []sandbox.PreviewConnection{{ConnID: "", BaseURL: "http://sub.other.test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pol.byConn[""] = failedExposer{pol.byConn[""]}
	svc.opts.Policy = pol
	reg, err := svc.setPreviewPort(t.Context(), "r1", 5173, "App", "/")
	if err != nil {
		t.Fatalf("savePreviewPort must degrade instead of failing: %v", err)
	}
	if reg.PublicURL != "" || reg.ProxyURL != "/preview/r1/5173/" || !strings.Contains(reg.Note, "path proxy") {
		t.Fatalf("expected degraded registration with note, got %+v", reg)
	}
	p := activePreviewOrFail(t, svc, "r1")
	if p.ExposeStrategy != settings.StrategyNone || p.DirectURL != "" {
		t.Fatalf("expected stored strategy none, got %+v", p)
	}
}
