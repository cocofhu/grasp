package tools

import (
	"testing"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []toolapi.Tool {
		return Bind(Inputs{
			AgentHandoff:       toolregtest.Action(t, "agent_handoff"),
			ListHandoffTargets: toolregtest.Action(t, "list_handoff_targets"),
		})
	})
}
