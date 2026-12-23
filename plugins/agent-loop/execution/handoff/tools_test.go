package handoff

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

func TestHandoffModeRejectsNonCanonicalProperties(t *testing.T) {
	for _, key := range []string{"WorkspaceMode", "workspacemode", "workspace_mode", "workspace", "Prompt", "RequestID"} {
		for _, duplicate := range []bool{false, true} {
			args := map[string]any{"agentName": "reviewer", "prompt": "review", key: "isolated"}
			if duplicate {
				args["workspaceMode"] = "inherit"
			}
			if _, err := decodeWorkspaceTool(grants.WorkspaceToolHandoff, args); err == nil {
				t.Errorf("accepted unexpected field %s (duplicate=%v)", key, duplicate)
			}
		}
	}
	args := map[string]any{"agentName": "reviewer", "prompt": "review"}
	for _, want := range []workspaceapi.WorkspaceMode{workspaceapi.WorkspaceInherit, workspaceapi.WorkspaceIsolate} {
		if want == workspaceapi.WorkspaceIsolate {
			args["workspaceMode"] = string(want)
		}
		if in, err := decodeWorkspaceTool(grants.WorkspaceToolHandoff, args); err != nil || in.WorkspaceMode != want {
			t.Fatalf("expected %q, got %q: %v", want, in.WorkspaceMode, err)
		}
	}
}
