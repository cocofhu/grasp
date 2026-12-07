package nodereg

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/nodereg/noderegtest"
)

func TestRegisteredNodeProvidersRunContracts(t *testing.T) {
	specs := Specs()
	names := make([]api.Name, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Type)
	}
	want := []api.Name{
		models.NodeTypeInput, models.NodeTypeOutput, models.NodeTypeSetVar,
		models.NodeTypeBranch, models.NodeTypeAgent, models.NodeTypeHumanGate,
	}
	if !slices.Equal(names, want) {
		t.Fatalf("registered node types = %v, want %v", names, want)
	}
	for _, name := range names {
		t.Run(string(name), func(t *testing.T) {
			provider, ok := Lookup(name)
			if !ok {
				t.Fatal("node type has no provider")
			}
			noderegtest.RunContractTests(t, func() api.Provider { return provider })
		})
	}
}
