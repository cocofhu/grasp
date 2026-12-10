// Package previewexposetest exercises the preview exposure provider contract.
package previewexposetest

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/origin"
)

const (
	subdomainBase      = "https://preview.other-site.com:9443"
	fixtureHexAlphabet = "0123456789abcdef"
	subdomainKey       = fixtureHexAlphabet + fixtureHexAlphabet
)

// RunContractTests checks the named provider's binding, public URL, and inbound behavior.
func RunContractTests(t *testing.T, name api.Name, newProvider api.Provider) {
	t.Helper()
	t.Run(string(name), func(t *testing.T) {
		ctx := t.Context()
		base, err := origin.ParseBase(subdomainBase)
		if err != nil {
			t.Fatal(err)
		}
		exposer := newProvider(ctx, base)
		if exposer == nil {
			t.Fatal("provider returned a nil exposer")
		}
		if got := exposer.Name(); got != string(name) {
			t.Fatalf("Name() = %q, want %q", got, name)
		}

		target := api.Target{Upstream: " \thttp://[2001:db8::1]:18080/// "}
		binding, err := exposer.Bind(ctx, target)
		if err != nil || binding.Strategy != name {
			t.Fatalf("Bind() = (%+v, %v), want strategy %q", binding, err, name)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()

		switch name {
		case api.Direct:
			checkStateless(t, canceled, exposer, target, binding, "http://[2001:db8::1]:18080/")
		case api.None:
			checkStateless(t, canceled, exposer, target, binding, "")
		case api.Subdomain:
			checkSubdomain(t, canceled, exposer, target, binding)
		default:
			t.Fatalf("no contract cases for provider %q", name)
		}
	})
}

func checkStateless(t *testing.T, canceled context.Context, exposer api.Exposer, target api.Target, binding api.Binding, wantURL string) {
	t.Helper()
	if binding.Key != "" {
		t.Errorf("stateless Bind() returned key %q", binding.Key)
	}
	if got, err := exposer.Bind(canceled, target); got != binding || err != nil {
		t.Errorf("Bind() after cancellation = (%+v, %v), want (%+v, nil)", got, err, binding)
	}
	if _, ok := exposer.(api.Inbound); ok {
		t.Error("stateless exposer implements inbound routing")
	}

	for _, b := range []api.Binding{{}, {Strategy: api.Subdomain, Key: subdomainKey}} {
		if got := exposer.URL(canceled, target, b); got != wantURL {
			t.Errorf("URL() with binding %+v = %q, want %q", b, got, wantURL)
		}
	}
	if got := exposer.URL(t.Context(), api.Target{}, binding); got != "" {
		t.Errorf("URL() with empty upstream = %q, want empty", got)
	}
}

func checkSubdomain(t *testing.T, canceled context.Context, exposer api.Exposer, target api.Target, binding api.Binding) {
	t.Helper()
	if len(binding.Key) != 32 || !origin.ValidKey(binding.Key) {
		t.Errorf("Bind() returned a non-canonical key %q", binding.Key)
	}
	if got, err := exposer.Bind(canceled, target); got != (api.Binding{}) || err != context.Canceled {
		t.Errorf("Bind() after cancellation = (%+v, %v), want empty binding and context.Canceled", got, err)
	}

	fixed := api.Binding{Strategy: api.Subdomain, Key: subdomainKey}
	const wantURL = "https://" + subdomainKey + ".preview.other-site.com:9443/"
	for _, ctx := range []context.Context{t.Context(), canceled} {
		if got := exposer.URL(ctx, target, fixed); got != wantURL {
			t.Errorf("URL() = %q, want %q", got, wantURL)
		}
	}
	for _, b := range []api.Binding{
		{Key: subdomainKey},
		{Strategy: api.Direct, Key: subdomainKey},
		{Strategy: api.Subdomain, Key: strings.ToUpper(subdomainKey)},
	} {
		if got := exposer.URL(t.Context(), target, b); got != "" {
			t.Errorf("URL() with binding %+v = %q, want empty", b, got)
		}
	}

	inbound, ok := exposer.(api.Inbound)
	if !ok {
		t.Fatal("subdomain exposer lacks inbound routing")
	}
	for _, tt := range []struct {
		host, wantKey string
		claimed       bool
	}{
		{strings.ToUpper(subdomainKey) + ".PREVIEW.OTHER-SITE.COM.:9443", subdomainKey, true},
		{"preview.other-site.com:9443", "", true},
		{subdomainKey + ".preview.other-site.com", "", true},
		{"extra." + subdomainKey + ".preview.other-site.com:9443", "", true},
		{subdomainKey + ".outside.other-site.com:9443", "", false},
	} {
		if key, claimed := inbound.MatchHost(canceled, tt.host); key != tt.wantKey || claimed != tt.claimed {
			t.Errorf("MatchHost(%q) = (%q, %v), want (%q, %v)", tt.host, key, claimed, tt.wantKey, tt.claimed)
		}
	}
}
