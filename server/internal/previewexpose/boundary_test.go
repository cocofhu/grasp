package previewexpose

import (
	"context"
	"strings"
	"testing"
)

func TestStatelessPreviewExposureBoundaries(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for _, tt := range []struct {
		name    string
		exposer Exposer
	}{
		{StrategyDirect, Direct()},
		{StrategyNone, None()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			target := Target{Upstream: "http://[2001:db8::1]:18080"}
			got, err := tt.exposer.Bind(ctx, target)
			if err != nil || got != (Binding{Strategy: tt.name}) {
				t.Fatalf("Bind on canceled context = (%+v, %v)", got, err)
			}
			if _, ok := tt.exposer.(Inbound); ok {
				t.Fatal("stateless exposer claims inbound traffic")
			}
		})
	}

	// Old rows can have an empty strategy. The direct formatter ignores the binding.
	for _, tt := range []struct {
		upstream string
		binding  Binding
		want     string
	}{
		{"", Binding{}, ""},
		{"  /// \t", Binding{Strategy: StrategyNone}, ""},
		{" \thttp://[2001:db8::1]:18080/// \n", Binding{}, "http://[2001:db8::1]:18080/"},
		{"http://preview.other-site.com:8080", Binding{Strategy: StrategySubdomain}, "http://preview.other-site.com:8080/"},
	} {
		if got := Direct().URL(Target{Upstream: tt.upstream}, tt.binding); got != tt.want {
			t.Errorf("direct URL(%q, %+v) = %q, want %q", tt.upstream, tt.binding, got, tt.want)
		}
	}
}

func TestSubdomainPreviewExposureBoundaries(t *testing.T) {
	base, err := ParseBase("https://preview.other-site.com:9443/")
	if err != nil {
		t.Fatal(err)
	}
	exposer := NewSubdomain(base)
	target := Target{Upstream: "http://127.0.0.1:18080"}
	if binding, err := exposer.Bind(nil, target); err != nil || binding.Strategy != StrategySubdomain || !ValidKey(binding.Key) {
		t.Fatalf("Bind on nil context = (%+v, %v)", binding, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if binding, err := exposer.Bind(ctx, target); err != context.Canceled || binding != (Binding{}) {
		t.Fatalf("Bind on canceled context = (%+v, %v), want empty binding and context.Canceled", binding, err)
	}

	const key = "0123456789abcdef0123456789abcdef"
	if got := exposer.URL(target, Binding{Strategy: StrategySubdomain, Key: key}); got != "https://"+key+".preview.other-site.com:9443/" {
		t.Fatalf("non-default port URL = %q", got)
	}
	for _, binding := range []Binding{
		{Key: key},
		{Strategy: StrategySubdomain, Key: strings.ToUpper(key)},
	} {
		if got := exposer.URL(target, binding); got != "" {
			t.Errorf("URL with invalid binding %+v = %q, want empty", binding, got)
		}
	}
	if got, claimed := exposer.MatchHost(key + ".PREVIEW.OTHER-SITE.COM.:9443"); got != key || !claimed {
		t.Fatalf("MatchHost with trailing dot and non-default port = (%q, %v)", got, claimed)
	}
	if got, claimed := exposer.MatchHost(key + ".preview.other-site.com"); got != "" || !claimed {
		t.Fatalf("MatchHost with missing non-default port = (%q, %v)", got, claimed)
	}
}

func TestPolicyCanonicalOriginSharesInboundInstance(t *testing.T) {
	policy, _, err := NewPolicy(PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Production:      true,
		Connections: []ConnSpec{
			{ConnID: "first", Transport: TransportGateway, BaseURL: "https://PREVIEW.OTHER-SITE.COM:443/"},
			{ConnID: "second", Transport: TransportGateway, BaseURL: "https://preview.other-site.com"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	selected := policy.For("first", true)
	inbound, ok := selected.(Inbound)
	if !ok || selected != policy.For("second", true) {
		t.Fatal("canonical-equivalent origins must select the same inbound-capable exposer")
	}
	inbounds := policy.Inbounds()
	if len(inbounds) != 1 || inbounds[0] != inbound {
		t.Fatalf("Inbounds() = %v, want only the selected instance", inbounds)
	}
}
