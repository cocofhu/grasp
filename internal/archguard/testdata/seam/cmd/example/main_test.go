package main

import (
	"testing"

	"example.com/formatseam/internal/consumer"
	"example.com/formatseam/internal/formatter"
	"example.com/formatseam/internal/formatter/api"
	"example.com/formatseam/internal/formatter/formattest"
)

func TestRegistryContractCoverage(t *testing.T) {
	registry := formatter.NewRegistry()
	names := registry.Names()
	if len(names) == 0 {
		t.Fatal("example registry has no providers")
	}
	tested := make(map[api.Name]bool, len(names))
	for _, name := range names {
		t.Logf("Running the formatter contract for %s", name)
		provider, ok := registry.Lookup(name)
		if !ok || provider == nil {
			t.Fatalf("registry lists %q without a provider", name)
		}
		formattest.RunContractTests(t, func() api.Provider {
			tested[name] = true
			return provider
		})
	}
	for _, name := range names {
		if !tested[name] {
			t.Errorf("registered provider %q did not run the contract", name)
		}
	}
}

func TestComposedConsumer(t *testing.T) {
	provider, ok := formatter.NewRegistry().Lookup(api.Uppercase)
	if !ok {
		t.Fatal("missing uppercase formatter")
	}
	if got := consumer.Format(t.Context(), provider, "Grasp"); got != "GRASP" {
		t.Errorf("consumer formatted text as %q, want GRASP", got)
	}
}
