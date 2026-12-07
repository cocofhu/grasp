package runtime

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime/adaptertest"
	"github.com/cocofhu/grasp/internal/runtime/api"
)

func TestRegisteredAgentAdaptersRunContracts(t *testing.T) {
	adapters := newAgentAdapterRegistry[*adaptertest.Probe]().Entries()
	var names []models.AcpBackend
	for _, adapter := range adapters {
		name := models.AcpBackend(adapter.Name)
		names = append(names, name)
		if _, ok := codingToolDefaults[name]; !ok {
			t.Errorf("adapter %q has no coding tool descriptor", name)
		}
		t.Run(string(name), func(t *testing.T) {
			adaptertest.RunContractTests(t, func() api.Adapter[*adaptertest.Probe] { return adapter })
		})
	}
	want := []models.AcpBackend{
		models.AcpBackendCursor, models.AcpBackendClaudeCode, models.AcpBackendCodeBuddy,
		models.AcpBackendTrae, models.AcpBackendOpenCode, models.AcpBackendCodex,
		models.AcpBackendDeepSeekHarness, models.AcpBackendKimiCode,
	}
	if len(names) != len(codingToolDefaults) || !slices.Equal(names, want) {
		t.Fatalf("registered adapters = %v, want %v with one per descriptor", names, want)
	}
}
