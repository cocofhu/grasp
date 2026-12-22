package tools

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/mcp/api"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return declarations(actions{
			AgentHandoff: toolregtest.Action(t, "agent_handoff"),
			SetPreview:   toolregtest.Action(t, "set_preview"),
		})
	})
}
