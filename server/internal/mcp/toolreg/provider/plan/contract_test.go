package plan

import (
	"testing"

	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return Tools(Actions{
			SetPlan:          toolregtest.Action(t, "set_plan"),
			GetPlan:          toolregtest.Action(t, "get_plan"),
			UpdatePlanStatus: toolregtest.Action(t, "update_plan_status"),
		})
	})
}
