package previewexpose

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/origin"
)

func TestStatelessPreviewExposureBoundaries(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for _, tt := range []struct {
		name    string
		exposer api.Exposer
	}{
		{StrategyDirect, registeredExposer(t.Context(), newRegistry(), api.Direct, origin.Base{})},
		{StrategyNone, registeredExposer(t.Context(), newRegistry(), api.None, origin.Base{})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			target := api.Target{Upstream: "http://[2001:db8::1]:18080"}
			got, err := tt.exposer.Bind(ctx, target)
			if err != nil || got != (api.Binding{Strategy: api.Name(tt.name)}) {
				t.Fatalf("Bind on canceled context = (%+v, %v)", got, err)
			}
			if _, ok := tt.exposer.(api.Inbound); ok {
				t.Fatal("stateless exposer claims inbound traffic")
			}
		})
	}

	// Old rows can have an empty strategy. The direct formatter ignores the binding.
	for _, tt := range []struct {
		upstream string
		binding  api.Binding
		want     string
	}{
		{"", api.Binding{}, ""},
		{"  /// \t", api.Binding{Strategy: api.None}, ""},
		{" \thttp://[2001:db8::1]:18080/// \n", api.Binding{}, "http://[2001:db8::1]:18080/"},
		{"http://preview.other-site.com:8080", api.Binding{Strategy: api.Subdomain}, "http://preview.other-site.com:8080/"},
	} {
		if got := registeredExposer(t.Context(), newRegistry(), api.Direct, origin.Base{}).URL(t.Context(), api.Target{Upstream: tt.upstream}, tt.binding); got != tt.want {
			t.Errorf("direct URL(%q, %+v) = %q, want %q", tt.upstream, tt.binding, got, tt.want)
		}
	}
}

func TestSubdomainPreviewExposureBoundaries(t *testing.T) {
	base, err := origin.ParseBase("https://preview.other-site.com:9443/")
	if err != nil {
		t.Fatal(err)
	}
	exposer := registeredExposer(t.Context(), newRegistry(), api.Subdomain, base)
	target := api.Target{Upstream: "http://127.0.0.1:18080"}
	if binding, err := exposer.Bind(nil, target); err != nil || binding.Strategy != api.Subdomain || !origin.ValidKey(binding.Key) {
		t.Fatalf("Bind on nil context = (%+v, %v)", binding, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if binding, err := exposer.Bind(ctx, target); err != context.Canceled || binding != (api.Binding{}) {
		t.Fatalf("Bind on canceled context = (%+v, %v), want empty binding and context.Canceled", binding, err)
	}

	const key = "0123456789abcdef0123456789abcdef"
	if got := exposer.URL(t.Context(), target, api.Binding{Strategy: api.Subdomain, Key: key}); got != "https://"+key+".preview.other-site.com:9443/" {
		t.Fatalf("non-default port URL = %q", got)
	}
	for _, binding := range []api.Binding{
		{Key: key},
		{Strategy: api.Subdomain, Key: strings.ToUpper(key)},
	} {
		if got := exposer.URL(t.Context(), target, binding); got != "" {
			t.Errorf("URL with invalid binding %+v = %q, want empty", binding, got)
		}
	}
	if got, claimed := exposer.(api.Inbound).MatchHost(t.Context(), key+".PREVIEW.OTHER-SITE.COM.:9443"); got != key || !claimed {
		t.Fatalf("MatchHost with trailing dot and non-default port = (%q, %v)", got, claimed)
	}
	if got, claimed := exposer.(api.Inbound).MatchHost(t.Context(), key+".preview.other-site.com"); got != "" || !claimed {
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
	selected := policy.For(t.Context(), "first", true)
	inbound, ok := selected.(api.Inbound)
	if !ok || selected != policy.For(t.Context(), "second", true) {
		t.Fatal("canonical-equivalent origins must select the same inbound-capable exposer")
	}
	inbounds := policy.Inbounds(t.Context())
	if len(inbounds) != 1 || inbounds[0] != inbound {
		t.Fatalf("Inbounds() = %v, want only the selected instance", inbounds)
	}
}
