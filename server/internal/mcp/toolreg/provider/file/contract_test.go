package file

import (
	"testing"

	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []api.Tool {
		return Tools(Actions{
			SendFile:           toolregtest.Action(t, "send_file"),
			UploadFileArtifact: toolregtest.Action(t, "upload_file_artifact"),
			SendArtifact:       toolregtest.Action(t, "send_artifact"),
		})
	})
}
