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

func TestStatelessPreviewExposureBoundaries(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for _, tt := range []struct {
		name    string
		exposer address.Exposer
	}{
		{settings.StrategyNone, registeredExposer(t.Context(), newRegistry(), address.None, origin.Base{})},
	} {
		t.Run(tt.name, func(t *testing.T) {

			got, err := tt.exposer.Bind(ctx)
			if err != nil || got != (address.Binding{Strategy: address.Name(tt.name)}) {
				t.Fatalf("Bind on canceled context = (%+v, %v)", got, err)
			}
			if _, ok := tt.exposer.(address.Inbound); ok {
				t.Fatal("stateless exposer claims inbound traffic")
			}
		})
	}

}

func TestSubdomainPreviewExposureBoundaries(t *testing.T) {
	base, err := origin.ParseBase("https://preview.other-site.com:9443/")
	if err != nil {
		t.Fatal(err)
	}
	exposer := registeredExposer(t.Context(), newRegistry(), address.Subdomain, base)

	if binding, err := exposer.Bind(nil); err != nil || binding.Strategy != address.Subdomain || !origin.ValidKey(binding.Key) {
		t.Fatalf("Bind on nil context = (%+v, %v)", binding, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if binding, err := exposer.Bind(ctx); err != context.Canceled || binding != (address.Binding{}) {
		t.Fatalf("Bind on canceled context = (%+v, %v), want empty binding and context.Canceled", binding, err)
	}

	key := strings.Repeat("0123456789abcdef", 2)
	if got := exposer.URL(t.Context(), address.Binding{Strategy: address.Subdomain, Key: key}, address.Target{Entry: "/"}); got != "https://"+key+".preview.other-site.com:9443/" {
		t.Fatalf("non-default port URL = %q", got)
	}
	for _, binding := range []address.Binding{
		{Key: key},
		{Strategy: address.Subdomain, Key: strings.ToUpper(key)},
	} {
		if got := exposer.URL(t.Context(), binding, address.Target{Entry: "/"}); got != "" {
			t.Errorf("URL with invalid binding %+v = %q, want empty", binding, got)
		}
	}
	if got, claimed := exposer.(address.Inbound).MatchHost(t.Context(), key+".PREVIEW.OTHER-SITE.COM.:9443"); got != key || !claimed {
		t.Fatalf("MatchHost with trailing dot and non-default port = (%q, %v)", got, claimed)
	}
	if got, claimed := exposer.(address.Inbound).MatchHost(t.Context(), key+".preview.other-site.com"); got != "" || !claimed {
		t.Fatalf("MatchHost with missing non-default port = (%q, %v)", got, claimed)
	}
}

func TestPolicyCanonicalOriginSharesInboundInstance(t *testing.T) {
	policy, _, err := NewPolicy(settings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com",
		Production:      true,
		Connections: []sandbox.PreviewConnection{
			{ConnID: "first", BaseURL: "https://PREVIEW.OTHER-SITE.COM:443/"},
			{ConnID: "second", BaseURL: "https://preview.other-site.com"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	selected := policy.forConnection("first", true)
	inbound, ok := selected.(address.Inbound)
	if !ok || selected != policy.forConnection("second", true) {
		t.Fatal("canonical-equivalent origins must select the same inbound-capable exposer")
	}
	inbounds := policy.inbounds
	if len(inbounds) != 1 || inbounds[0] != inbound {
		t.Fatalf("Inbounds() = %v, want only the selected instance", inbounds)
	}
}
