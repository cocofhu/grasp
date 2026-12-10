package previewexpose

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/previewexposetest"
)

func TestRegisteredPreviewProvidersRunContract(t *testing.T) {
	registry := newRegistry()
	names := registry.Names()
	want := []api.Name{api.Direct, api.None, api.Subdomain}
	if !slices.Equal(names, want) {
		t.Fatalf("registered preview providers = %v, want %v", names, want)
	}
	for _, name := range names {
		t.Run(string(name), func(t *testing.T) {
			provider, ok := registry.Lookup(name)
			if !ok || provider == nil {
				t.Fatalf("preview provider %q not registered", name)
			}
			previewexposetest.RunContractTests(t, name, provider)
		})
	}
}
