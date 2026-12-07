package outcome

import (
	"testing"

	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return Tools(Actions{
			NodeComplete: toolregtest.Action(t, "node_complete"),
		})
	})
}
