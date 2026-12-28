package tools

import (
	"testing"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []toolapi.Tool {
		return declarations(actions{
			ShareArtifact:    toolregtest.Action(t, "share_artifact"),
			PinArtifact:      toolregtest.Action(t, "pin_artifact"),
			ListArtifacts:    toolregtest.Action(t, "list_artifacts"),
			ReadArtifact:     toolregtest.Action(t, "read_artifact"),
			RegisterArtifact: toolregtest.Action(t, "register_artifact"),
			SendArtifact:     toolregtest.Action(t, "send_artifact"),
			SendFile:         toolregtest.Action(t, "send_file"),
		})
	})
}
