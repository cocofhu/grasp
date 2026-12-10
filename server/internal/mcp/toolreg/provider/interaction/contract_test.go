package interaction

import (
	"testing"

	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return Tools(Actions{
			AskQuestion: toolregtest.Action(t, "ask_question"),
			AskForm:     toolregtest.Action(t, "ask_form"),
		})
	})
}
