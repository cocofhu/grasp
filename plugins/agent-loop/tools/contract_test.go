package tools

import (
	"testing"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []toolapi.Tool {
		return Bind(Inputs{
			CreateSession: toolregtest.Action(t, "create_session"),
			ListSessions:  toolregtest.Action(t, "list_sessions"),
			SendMessage:   toolregtest.Action(t, "send_message"),
			GetMessages:   toolregtest.Action(t, "get_messages"),
		})
	})
}
