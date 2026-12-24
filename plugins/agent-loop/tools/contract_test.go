package tools

import (
	"testing"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []toolapi.Tool {
		return declarations(actions{
			AgentHandoff: toolregtest.Action(t, "agent_handoff"),
			SetPreview:   toolregtest.Action(t, "set_preview"),
		})
	})
}
