package page

import (
	"testing"

	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return Tools(Actions{
			PageState:  toolregtest.Action(t, "page_state"),
			PageClick:  toolregtest.Action(t, "page_click"),
			PageInput:  toolregtest.Action(t, "page_input"),
			PageSelect: toolregtest.Action(t, "page_select"),
			PageScroll: toolregtest.Action(t, "page_scroll"),
		})
	})
}
