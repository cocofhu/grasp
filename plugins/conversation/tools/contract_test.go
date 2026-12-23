package tools

import (
	"testing"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []toolapi.Tool {
		return declarations(actions{
			AskQuestion: toolregtest.Action(t, "ask_question"),
			AskForm:     toolregtest.Action(t, "ask_form"),
			GetHistory:  toolregtest.Action(t, "get_history"),
		})
	})
}
