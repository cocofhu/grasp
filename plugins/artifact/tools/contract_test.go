package tools

import (
	"testing"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []toolapi.Tool {
		return declarations(actions{
			SetArtifactPreview:  toolregtest.Action(t, "set_artifact_preview"),
			ListArtifacts:       toolregtest.Action(t, "list_artifacts"),
			ReadArtifact:        toolregtest.Action(t, "read_artifact"),
			WriteArtifact:       toolregtest.Action(t, "write_artifact"),
			SendArtifact:        toolregtest.Action(t, "send_artifact"),
			UploadFileArtifact:  toolregtest.Action(t, "upload_file_artifact"),
			UploadImageArtifact: toolregtest.Action(t, "upload_image_artifact"),
			SendFile:            toolregtest.Action(t, "send_file"),
		})
	})
}
