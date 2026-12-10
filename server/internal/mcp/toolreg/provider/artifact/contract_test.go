package artifact

import (
	"testing"

	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return Tools(Actions{
			WriteArtifact:       toolregtest.Action(t, "write_artifact"),
			ReadArtifact:        toolregtest.Action(t, "read_artifact"),
			ListArtifacts:       toolregtest.Action(t, "list_artifacts"),
			UploadImageArtifact: toolregtest.Action(t, "upload_image_artifact"),
		})
	})
}
