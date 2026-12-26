// Package addresstest exercises the preview exposure provider contract.
package addresstest

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/origin"
)

const (
	subdomainBase      = "https://preview.other-site.com:9443"
	fixtureHexAlphabet = "0123456789abcdef"
	subdomainKey       = fixtureHexAlphabet + fixtureHexAlphabet
)

// RunContractTests checks the named provider's binding, public URL, and inbound behavior.
func RunContractTests(t *testing.T, name address.Name, newProvider address.Provider) {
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

		binding, err := exposer.Bind(ctx)
		if err != nil || binding.Strategy != name {
			t.Fatalf("Bind() = (%+v, %v), want strategy %q", binding, err, name)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()

		switch name {
		case address.None:
			checkPath(t, canceled, exposer, binding)
		case address.Subdomain:
			checkSubdomain(t, canceled, exposer, binding)
		default:
			t.Fatalf("no contract cases for provider %q", name)
		}
	})
}

func checkPath(t *testing.T, canceled context.Context, exposer address.Exposer, binding address.Binding) {
	t.Helper()
	if binding.Key != "" {
		t.Errorf("stateless Bind() returned key %q", binding.Key)
	}
	if got, err := exposer.Bind(canceled); got != binding || err != nil {
		t.Errorf("Bind() after cancellation = (%+v, %v), want (%+v, nil)", got, err, binding)
	}
	if _, ok := exposer.(address.Inbound); ok {
		t.Error("stateless exposer implements inbound routing")
	}

	target := address.Target{Mount: "/preview/chat/5173", Entry: "/app/a%2Fb?k=1&k=2"}
	for _, b := range []address.Binding{{}, {Strategy: address.Subdomain, Key: subdomainKey}, {Strategy: address.None, Key: subdomainKey}} {
		if got := exposer.URL(canceled, b, target); got != "" {
			t.Errorf("URL() with binding %+v = %q, want empty", b, got)
		}
	}
	if got := exposer.URL(t.Context(), binding, target); got != "/preview/chat/5173/app/a%2Fb?k=1&k=2" {
		t.Errorf("proxy URL = %q", got)
	}
}

func checkSubdomain(t *testing.T, canceled context.Context, exposer address.Exposer, binding address.Binding) {
	t.Helper()
	if len(binding.Key) != 32 || !origin.ValidKey(binding.Key) {
		t.Errorf("Bind() returned a non-canonical key %q", binding.Key)
	}
	if got, err := exposer.Bind(canceled); got != (address.Binding{}) || err != context.Canceled {
		t.Errorf("Bind() after cancellation = (%+v, %v), want empty binding and context.Canceled", got, err)
	}

	fixed := address.Binding{Strategy: address.Subdomain, Key: subdomainKey}
	target := address.Target{Mount: "/preview/chat/5173", Entry: "/app/a%2Fb?k=1&k=2"}
	const wantURL = "https://" + subdomainKey + ".preview.other-site.com:9443/app/a%2Fb?k=1&k=2"
	for _, ctx := range []context.Context{t.Context(), canceled} {
		if got := exposer.URL(ctx, fixed, target); got != wantURL {
			t.Errorf("URL() = %q, want %q", got, wantURL)
		}
	}
	for _, b := range []address.Binding{
		{Key: subdomainKey},
		{Strategy: address.None, Key: subdomainKey},
		{Strategy: address.Subdomain, Key: strings.ToUpper(subdomainKey)},
	} {
		if got := exposer.URL(t.Context(), b, target); got != "" {
			t.Errorf("URL() with binding %+v = %q, want empty", b, got)
		}
	}

	inbound, ok := exposer.(address.Inbound)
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
