package preview

import (
	"testing"

	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return Tools(Actions{
			SetPreview:         toolregtest.Action(t, "set_preview"),
			SetArtifactPreview: toolregtest.Action(t, "set_artifact_preview"),
		})
	})
}
