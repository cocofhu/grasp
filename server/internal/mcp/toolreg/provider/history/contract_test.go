package history

import (
	"testing"

	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return Tools(Actions{
			GetHistory:    toolregtest.Action(t, "get_history"),
			ReadReference: toolregtest.Action(t, "read_reference"),
		})
	})
}
