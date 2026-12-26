package preview

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/origin"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/settings"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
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

func TestPreviewUnmountBoundaries(t *testing.T) {
	base, err := origin.ParseBase("https://apps.other-site.com")
	if err != nil {
		t.Fatal(err)
	}
	a := addresses{strategy: registeredExposer(t.Context(), newRegistry(), address.Subdomain, base)}
	rec := previewtypes.PreviewPort{SessionID: "chat", Port: 5173}
	const entry = "/nested/a%2Fb/item?tag=a%2Bb&tag=x+y&empty="
	if _, _, err := a.Bind(t.Context(), &rec, previewtypes.PreviewPort{}, entry); err != nil {
		t.Fatal(err)
	}
	if got := a.DirectURL(t.Context(), rec); got != "https://"+rec.ExposeKey+".apps.other-site.com"+entry {
		t.Fatalf("direct URL = %q", got)
	}

	var svc Service
	for _, suffix := range []string{entry, "//other.test", `/\other.test`, "/%2fother.test", "/%5Cother.test", "/a/%2e%2e/b"} {
		rec.ProxyURL = address.Mount(rec.SessionID, rec.Port) + suffix
		u, err := url.ParseRequestURI(rec.ProxyURL)
		if err != nil {
			t.Fatal(err)
		}
		before := *u
		_, ok := svc.StripPreviewMount(u, rec.SessionID, rec.Port)
		if suffix == entry {
			if !ok || u.RequestURI() != entry {
				t.Fatalf("stripped entry = %q, %v", u.RequestURI(), ok)
			}
			continue
		}
		if ok || *u != before || a.DirectURL(t.Context(), rec) != "" {
			t.Errorf("invalid entry %q was accepted or changed the request", suffix)
		}
	}
}
