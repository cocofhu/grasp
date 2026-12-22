package tools

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/mcp/api"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return declarations(actions{
			AskQuestion: toolregtest.Action(t, "ask_question"),
			AskForm:     toolregtest.Action(t, "ask_form"),
			GetHistory:  toolregtest.Action(t, "get_history"),
		})
	})
}
