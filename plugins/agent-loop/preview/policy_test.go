package preview

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/origin"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/settings"
	sandbox "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

func TestParseBaseAndMatchHost(t *testing.T) {
	base, err := origin.ParseBase("https://Preview.Example.COM:443/")
	if err != nil {
		t.Fatalf("ParseBase: %v", err)
	}
	if base.Origin() != "https://preview.example.com" || base.Port() != "" {
		t.Fatalf("unexpected normalized base: origin=%q port=%q", base.Origin(), base.Port())
	}

	withPort, err := origin.ParseBase("http://preview.example.com:8080")
	if err != nil {
		t.Fatalf("ParseBase with port: %v", err)
	}
	if withPort.Origin() != "http://preview.example.com:8080" || withPort.Port() != "8080" {
		t.Fatalf("unexpected port base: %q", withPort.Origin())
	}

	for _, bad := range []string{
		"",
		"ftp://preview.example.com",
		"http://127.0.0.1:8080",
		"https://10.0.0.5",
		"http://[::1]:8080",
		"https://user:pass@preview.example.com",
		"https://preview.example.com/path",
		"https://preview.example.com?q=1",
		"https://preview.example.com#frag",
		"https://preview.example.com.",
		"https://bad_label.example.com",
		"https://preview.example.com:99999",
	} {
		if _, err := origin.ParseBase(bad); err == nil {
			t.Errorf("ParseBase(%q) unexpectedly succeeded", bad)
		}
	}

	sub := registeredExposer(t.Context(), newRegistry(), address.Subdomain, base)
	key, err := origin.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	if got := sub.URL(t.Context(), address.Binding{Strategy: address.Subdomain, Key: key}, address.Target{Entry: "/"}); got != "https://"+key+".preview.example.com/" {
		t.Fatalf("URL = %q", got)
	}
	if got := sub.URL(t.Context(), address.Binding{Strategy: address.None, Key: key}, address.Target{Entry: "/"}); got != "" {
		t.Fatalf("mismatched strategy must return empty URL, got %q", got)
	}
	if got := sub.URL(t.Context(), address.Binding{Strategy: address.Subdomain, Key: "not-a-key"}, address.Target{Entry: "/"}); got != "" {
		t.Fatalf("invalid key must return empty URL, got %q", got)
	}

	cases := []struct {
		host    string
		wantKey string
		claimed bool
	}{
		{key + ".preview.example.com", key, true},
		{key + ".preview.example.com:443", key, true},
		{strings.ToUpper(key) + ".PREVIEW.EXAMPLE.COM", key, true},
		{"preview.example.com", "", true},
		{"unknown.preview.example.com", "", true},
		{"a." + key + ".preview.example.com", "", true},
		{key + ".preview.example.com:8443", "", true},
		{"grasp.example.com", "", false},
		{"evilpreview.example.com", "", false},
	}
	for _, tc := range cases {
		gotKey, claimed := sub.(address.Inbound).MatchHost(t.Context(), tc.host)
		if gotKey != tc.wantKey || claimed != tc.claimed {
			t.Errorf("MatchHost(%q) = (%q, %v), want (%q, %v)", tc.host, gotKey, claimed, tc.wantKey, tc.claimed)
		}
	}

	for host, want := range map[string]bool{
		key + ".retired.example.com":       true,
		key + ".retired.example.com:8080":  true,
		strings.ToUpper(key) + ".OLD.TEST": true,
		key:                                false,
		"grasp.example.com":                false,
		"a." + key + ".example.com":        false,
		key[:31] + ".example.com":          false,
	} {
		if got := origin.TicketHost(host); got != want {
			t.Errorf("TicketHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestRetiredTicketHostSparesPlatformHost(t *testing.T) {
	platformKey, err := origin.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	otherKey, err := origin.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := NewPolicy(settings.PolicyOptions{
		GlobalStrategy:  settings.StrategyNone,
		PublicAdvertise: "https://" + platformKey + ".example.com",
		Connections:     []sandbox.PreviewConnection{{ConnID: ""}},
	})
	if err != nil {
		t.Fatalf("NewPolicy: %v", err)
	}
	for host, want := range map[string]bool{
		platformKey + ".example.com":                   false,
		platformKey + ".example.com:443":               false,
		strings.ToUpper(platformKey) + ".EXAMPLE.COM.": false,
		otherKey + ".example.com":                      true,
		platformKey + ".retired.example.net":           true,
		"grasp.example.com":                            false,
	} {
		if got := p.retiredTicketHost(host); got != want {
			t.Errorf("RetiredTicketHost(%q) = %v, want %v", host, got, want)
		}
	}
	var nilPolicy *Policy
	if !nilPolicy.retiredTicketHost(otherKey + ".example.com") {
		t.Error("nil policy should still treat ticket hosts as retired")
	}
}

func TestPolicyEffectiveRulesAndValidation(t *testing.T) {
	t.Run("effective rules matrix", checkEffectivePreviewRules)

	t.Run("explicit conn auto overrides global none", func(t *testing.T) {
		p, _, err := NewPolicy(settings.PolicyOptions{
			GlobalStrategy:  settings.StrategyNone,
			PublicAdvertise: "http://grasp.example.com",
			Connections: []sandbox.PreviewConnection{
				{ConnID: ""}, // inherits global none
				{ConnID: "dir-auto", Strategy: settings.StrategyAuto}, // explicit auto + no base -> none
			},
		})
		if err != nil {
			t.Fatalf("NewPolicy: %v", err)
		}
		if p.forConnection("", true).Name() != settings.StrategyNone {
			t.Fatalf("default connection = %s", p.forConnection("", true).Name())
		}
		if p.forConnection("dir-auto", true).Name() != settings.StrategyNone {
			t.Fatalf("dir-auto = %s", p.forConnection("dir-auto", true).Name())
		}
	})

	t.Run("explicit conn auto inherits the global strategy", func(t *testing.T) {
		p, _, err := NewPolicy(settings.PolicyOptions{
			GlobalStrategy:  settings.StrategyNone,
			PublicAdvertise: "http://grasp.example.com",
			Connections: []sandbox.PreviewConnection{
				{ConnID: "dir-auto", Strategy: settings.StrategyAuto},
			},
		})
		if err != nil {
			t.Fatalf("NewPolicy: %v", err)
		}
		if p.forConnection("dir-auto", true).Name() != settings.StrategyNone {
			t.Fatalf("dir-auto = %s, want none from global", p.forConnection("dir-auto", true).Name())
		}
	})

	t.Run("validation rejects invalid configs", checkInvalidPreviewRules)
}

func checkEffectivePreviewRules(t *testing.T) {
	p, warnings, err := NewPolicy(settings.PolicyOptions{
		GlobalStrategy:  settings.StrategyAuto,
		GlobalBaseURL:   "https://shared.other-site.com",
		PublicAdvertise: "https://grasp.example.com",
		Production:      true,
		Connections: []sandbox.PreviewConnection{
			{ConnID: ""},        // auto -> direct
			{ConnID: "gw-auto"}, // auto + global base -> subdomain (shared)
			{ConnID: "gw-own", BaseURL: "https://e2b.third-site.com"}, // auto + own base -> subdomain (own)
			{ConnID: "gw-none", Strategy: settings.StrategyNone},      // explicit none
			{ConnID: "dir-sub", Strategy: settings.StrategySubdomain}, // direct explicitly using subdomain (shared)
			{ConnID: "dir-none", Strategy: settings.StrategyNone},     // direct explicitly none
		},
	})
	if err != nil || len(warnings) != 0 {
		t.Fatalf("NewPolicy: warn=%v err=%v", warnings, err)
	}
	if p.forConnection("", true).Name() != settings.StrategySubdomain {
		t.Fatalf("default connection = %s", p.forConnection("", true).Name())
	}
	if p.forConnection("gw-auto", true).Name() != settings.StrategySubdomain {
		t.Fatalf("gw-auto = %s", p.forConnection("gw-auto", true).Name())
	}
	if p.forConnection("gw-auto", true) != p.forConnection("dir-sub", true) {
		t.Fatal("connections sharing the same base_url must share one SubdomainExposer instance")
	}
	if p.forConnection("gw-own", true) == p.forConnection("gw-auto", true) {
		t.Fatal("connections with distinct base_urls must use distinct SubdomainExposer instances")
	}
	if p.forConnection("gw-none", true).Name() != settings.StrategyNone || p.forConnection("dir-none", true).Name() != settings.StrategyNone {
		t.Fatal("explicit none failed")
	}
	if p.forConnection("unknown", false).Name() != settings.StrategyNone || p.forConnection("unknown", true).Name() != settings.StrategyNone {
		t.Fatal("unknown connection must fail closed to none")
	}
	if len(p.inbounds) != 2 {
		t.Fatalf("expected 2 deduplicated inbounds, got %d", len(p.inbounds))
	}
}

func checkInvalidPreviewRules(t *testing.T) {
	badCases := []struct {
		name string
		opts settings.PolicyOptions
	}{
		{
			name: "global direct forbidden",
			opts: settings.PolicyOptions{GlobalStrategy: "direct", PublicAdvertise: "http://grasp.example.com", Connections: []sandbox.PreviewConnection{{ConnID: ""}}},
		},
		{
			name: "Runner with direct exposure",
			opts: settings.PolicyOptions{PublicAdvertise: "http://grasp.example.com", Connections: []sandbox.PreviewConnection{{ConnID: "e2b", Strategy: "direct"}}},
		},
		{
			name: "subdomain without base_url",
			opts: settings.PolicyOptions{PublicAdvertise: "http://grasp.example.com", Connections: []sandbox.PreviewConnection{{ConnID: "e2b", Strategy: settings.StrategySubdomain}}},
		},
		{
			name: "overlapping distinct base_urls",
			opts: settings.PolicyOptions{
				PublicAdvertise: "https://grasp.example.com",
				Production:      true,
				Connections: []sandbox.PreviewConnection{
					{ConnID: "a", BaseURL: "https://preview.other-site.com"},
					{ConnID: "b", BaseURL: "https://e2b.preview.other-site.com"},
				},
			},
		},
		{
			name: "unknown strategy",
			opts: settings.PolicyOptions{GlobalStrategy: "tunnel", PublicAdvertise: "http://grasp.example.com"},
		},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := NewPolicy(tc.opts); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestSubdomainBindAndDirectExposer(t *testing.T) {
	base, _ := origin.ParseBase("http://preview.other.test")
	sub := registeredExposer(t.Context(), newRegistry(), address.Subdomain, base)
	b, err := sub.Bind(context.Background())
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if b.Strategy != address.Subdomain || !origin.ValidKey(b.Key) {
		t.Fatalf("unexpected binding: %+v", b)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := sub.Bind(ctx); err == nil {
		t.Fatal("expected canceled context error")
	}

	if got := registeredExposer(t.Context(), newRegistry(), address.None, origin.Base{}).URL(t.Context(), address.Binding{Strategy: "direct"}, address.Target{Entry: "/"}); got != "" {
		t.Fatalf("None().URL = %q", got)
	}
}
