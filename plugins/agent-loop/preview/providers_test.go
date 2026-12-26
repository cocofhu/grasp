package preview

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/addresstest"
)

func TestRegisteredPreviewProvidersRunContract(t *testing.T) {
	registry := newRegistry()
	names := registry.Names()
	want := []address.Name{address.None, address.Subdomain}
	if !slices.Equal(names, want) {
		t.Fatalf("registered preview providers = %v, want %v", names, want)
	}
	for _, name := range names {
		t.Run(string(name), func(t *testing.T) {
			provider, ok := registry.Lookup(name)
			if !ok || provider == nil {
				t.Fatalf("preview provider %q not registered", name)
			}
			addresstest.RunContractTests(t, name, provider)
		})
	}
}
