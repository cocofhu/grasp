package previewexpose

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/origin"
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

	sub := registeredExposer(t.Context(), newRegistry(), api.Subdomain, base)
	key, err := origin.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	if got := sub.URL(t.Context(), api.Target{}, api.Binding{Strategy: api.Subdomain, Key: key}); got != "https://"+key+".preview.example.com/" {
		t.Fatalf("URL = %q", got)
	}
	if got := sub.URL(t.Context(), api.Target{}, api.Binding{Strategy: api.None, Key: key}); got != "" {
		t.Fatalf("mismatched strategy must return empty URL, got %q", got)
	}
	if got := sub.URL(t.Context(), api.Target{}, api.Binding{Strategy: api.Subdomain, Key: "not-a-key"}); got != "" {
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
		gotKey, claimed := sub.(api.Inbound).MatchHost(t.Context(), tc.host)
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
	p, _, err := NewPolicy(PolicyOptions{
		GlobalStrategy:  StrategyNone,
		PublicAdvertise: "https://" + platformKey + ".example.com",
		Connections:     []ConnSpec{{ConnID: "", Transport: "direct"}},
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
		if got := p.RetiredTicketHost(t.Context(), host); got != want {
			t.Errorf("RetiredTicketHost(%q) = %v, want %v", host, got, want)
		}
	}
	var nilPolicy *Policy
	if !nilPolicy.RetiredTicketHost(t.Context(), otherKey+".example.com") {
		t.Error("nil policy should still treat ticket hosts as retired")
	}
}

func TestPolicyEffectiveRulesAndValidation(t *testing.T) {
	t.Run("effective rules matrix", func(t *testing.T) {
		p, warnings, err := NewPolicy(PolicyOptions{
			GlobalStrategy:   StrategyAuto,
			GlobalBaseURL:    "https://shared.other-site.com",
			PrivateEndpoints: false,
			PublicAdvertise:  "https://grasp.example.com",
			Production:       true,
			Connections: []ConnSpec{
				{ConnID: "", Transport: "direct"},                                               // auto -> direct
				{ConnID: "gw-auto", Transport: "gateway"},                                       // auto + global base -> subdomain (shared)
				{ConnID: "gw-own", Transport: "gateway", BaseURL: "https://e2b.third-site.com"}, // auto + own base -> subdomain (own)
				{ConnID: "gw-none", Transport: "gateway", Strategy: StrategyNone},               // explicit none
				{ConnID: "dir-sub", Transport: "direct", Strategy: StrategySubdomain},           // direct explicitly using subdomain (shared)
				{ConnID: "dir-none", Transport: "direct", Strategy: StrategyNone},               // direct explicitly none
			},
		})
		if err != nil || len(warnings) != 0 {
			t.Fatalf("NewPolicy: warn=%v err=%v", warnings, err)
		}
		if p.For(t.Context(), "", true).Name() != StrategyDirect {
			t.Fatalf("default connection = %s", p.For(t.Context(), "", true).Name())
		}
		if p.For(t.Context(), "gw-auto", true).Name() != StrategySubdomain {
			t.Fatalf("gw-auto = %s", p.For(t.Context(), "gw-auto", true).Name())
		}
		if p.For(t.Context(), "gw-auto", true) != p.For(t.Context(), "dir-sub", true) {
			t.Fatal("connections sharing the same base_url must share one SubdomainExposer instance")
		}
		if p.For(t.Context(), "gw-own", true) == p.For(t.Context(), "gw-auto", true) {
			t.Fatal("connections with distinct base_urls must use distinct SubdomainExposer instances")
		}
		if p.For(t.Context(), "gw-none", true).Name() != StrategyNone || p.For(t.Context(), "dir-none", true).Name() != StrategyNone {
			t.Fatal("explicit none failed")
		}
		if p.For(t.Context(), "unknown", false).Name() != StrategyNone || p.For(t.Context(), "unknown", true).Name() != StrategyNone {
			t.Fatal("unknown connection must fail closed to none")
		}
		if len(p.Inbounds(t.Context())) != 2 {
			t.Fatalf("expected 2 deduplicated inbounds, got %d", len(p.Inbounds(t.Context())))
		}
	})

	t.Run("private_endpoints affects auto only and explicit conn auto overrides global none", func(t *testing.T) {
		p, _, err := NewPolicy(PolicyOptions{
			GlobalStrategy:   StrategyNone,
			PrivateEndpoints: true,
			PublicAdvertise:  "http://grasp.example.com",
			Connections: []ConnSpec{
				{ConnID: "", Transport: "direct"},                                       // inherits global none
				{ConnID: "dir-explicit", Transport: "direct", Strategy: StrategyDirect}, // explicit direct overrides private_endpoints
				{ConnID: "dir-auto", Transport: "direct", Strategy: StrategyAuto},       // explicit auto + private_endpoints + no base -> none
			},
		})
		if err != nil {
			t.Fatalf("NewPolicy: %v", err)
		}
		if p.For(t.Context(), "", true).Name() != StrategyNone {
			t.Fatalf("default connection = %s", p.For(t.Context(), "", true).Name())
		}
		if p.For(t.Context(), "dir-explicit", true).Name() != StrategyDirect {
			t.Fatalf("dir-explicit = %s", p.For(t.Context(), "dir-explicit", true).Name())
		}
		if p.For(t.Context(), "dir-auto", true).Name() != StrategyNone {
			t.Fatalf("dir-auto = %s", p.For(t.Context(), "dir-auto", true).Name())
		}
	})

	t.Run("explicit conn auto inherits the global strategy", func(t *testing.T) {
		p, _, err := NewPolicy(PolicyOptions{
			GlobalStrategy:  StrategyNone,
			PublicAdvertise: "http://grasp.example.com",
			Connections: []ConnSpec{
				{ConnID: "dir-auto", Transport: "direct", Strategy: StrategyAuto},
			},
		})
		if err != nil {
			t.Fatalf("NewPolicy: %v", err)
		}
		if p.For(t.Context(), "dir-auto", true).Name() != StrategyNone {
			t.Fatalf("dir-auto = %s, want none from global", p.For(t.Context(), "dir-auto", true).Name())
		}
	})

	t.Run("validation rejects invalid configs", func(t *testing.T) {
		badCases := []struct {
			name string
			opts PolicyOptions
		}{
			{
				name: "global direct forbidden",
				opts: PolicyOptions{GlobalStrategy: StrategyDirect, PublicAdvertise: "http://grasp.example.com", Connections: []ConnSpec{{ConnID: "", Transport: "direct"}}},
			},
			{
				name: "gateway transport with direct",
				opts: PolicyOptions{PublicAdvertise: "http://grasp.example.com", Connections: []ConnSpec{{ConnID: "e2b", Transport: "gateway", Strategy: StrategyDirect}}},
			},
			{
				name: "subdomain without base_url",
				opts: PolicyOptions{PublicAdvertise: "http://grasp.example.com", Connections: []ConnSpec{{ConnID: "e2b", Transport: "gateway", Strategy: StrategySubdomain}}},
			},
			{
				name: "overlapping distinct base_urls",
				opts: PolicyOptions{
					PublicAdvertise: "https://grasp.example.com",
					Production:      true,
					Connections: []ConnSpec{
						{ConnID: "a", Transport: "gateway", BaseURL: "https://preview.other-site.com"},
						{ConnID: "b", Transport: "gateway", BaseURL: "https://e2b.preview.other-site.com"},
					},
				},
			},
			{
				name: "unknown strategy",
				opts: PolicyOptions{GlobalStrategy: "tunnel", PublicAdvertise: "http://grasp.example.com"},
			},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				if _, _, err := NewPolicy(tc.opts); err == nil {
					t.Fatalf("expected error for %s", tc.name)
				}
			})
		}
	})
}

func TestSubdomainBindAndDirectExposer(t *testing.T) {
	base, _ := origin.ParseBase("http://preview.other.test")
	sub := registeredExposer(t.Context(), newRegistry(), api.Subdomain, base)
	b, err := sub.Bind(context.Background(), api.Target{})
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if b.Strategy != api.Subdomain || !origin.ValidKey(b.Key) {
		t.Fatalf("unexpected binding: %+v", b)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := sub.Bind(ctx, api.Target{}); err == nil {
		t.Fatal("expected canceled context error")
	}

	if got := registeredExposer(t.Context(), newRegistry(), api.Direct, origin.Base{}).URL(t.Context(), api.Target{Upstream: "http://10.0.0.5:18080/"}, api.Binding{Strategy: api.Direct}); got != "http://10.0.0.5:18080/" {
		t.Fatalf("Direct().URL = %q", got)
	}
	if got := registeredExposer(t.Context(), newRegistry(), api.Direct, origin.Base{}).URL(t.Context(), api.Target{}, api.Binding{Strategy: api.Direct}); got != "" {
		t.Fatalf("Direct().URL empty upstream = %q", got)
	}
	if got := registeredExposer(t.Context(), newRegistry(), api.None, origin.Base{}).URL(t.Context(), api.Target{Upstream: "http://10.0.0.5:18080"}, api.Binding{Strategy: api.Direct}); got != "" {
		t.Fatalf("None().URL = %q", got)
	}
}
