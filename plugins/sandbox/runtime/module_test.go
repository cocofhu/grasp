package runtime

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime/adaptertest"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime/api"
)

func TestRegisteredAgentAdaptersRunContracts(t *testing.T) {
	adapters := newAgentAdapterRegistry[*adaptertest.Probe]().Entries()
	backends := clicatalog.Backends()
	var names []clicatalog.Backend
	for _, adapter := range adapters {
		name := clicatalog.Backend(adapter.Name)
		names = append(names, name)
		if !slices.Contains(backends, name) {
			t.Errorf("adapter %q has no coding tool descriptor", name)
		}
		t.Run(string(name), func(t *testing.T) {
			adaptertest.RunContractTests(t, func() api.Adapter[*adaptertest.Probe] { return adapter })
		})
	}
	want := []clicatalog.Backend{clicatalog.BackendCursor, clicatalog.BackendClaudeCode, clicatalog.BackendCodeBuddy, clicatalog.BackendTrae, clicatalog.BackendOpenCode, clicatalog.BackendCodex, clicatalog.BackendDeepSeekHarness, clicatalog.BackendKimiCode}
	if len(names) != len(backends) || !slices.Equal(names, want) {
		t.Fatalf("registered adapters = %v, want %v with one per descriptor", names, want)
	}
}
