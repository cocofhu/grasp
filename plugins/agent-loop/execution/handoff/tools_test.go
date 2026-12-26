package handoff

import (
	"testing"

	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

func TestHandoffModeRejectsNonCanonicalProperties(t *testing.T) {
	for _, key := range []string{"WorkspaceMode", "workspacemode", "workspace_mode", "workspace", "Prompt", "RequestID"} {
		for _, duplicate := range []bool{false, true} {
			args := map[string]any{"agentName": "reviewer", "prompt": "review", key: "isolated"}
			if duplicate {
				args["workspaceMode"] = "inherit"
			}
			if decodeHandoff(&handoffInput{}, args) {
				t.Errorf("accepted unexpected field %s (duplicate=%v)", key, duplicate)
			}
		}
	}
	args := map[string]any{"agentName": "reviewer", "prompt": "review"}
	for _, want := range []workspaceapi.WorkspaceMode{workspaceapi.WorkspaceInherit, workspaceapi.WorkspaceIsolate} {
		if want == workspaceapi.WorkspaceIsolate {
			args["workspaceMode"] = string(want)
		}
		var in handoffInput
		if !decodeHandoff(&in, args) || in.WorkspaceMode != want {
			t.Fatalf("expected %q, got %q", want, in.WorkspaceMode)
		}
	}
}

func TestHandoffRejectsNullProperties(t *testing.T) {
	for _, key := range []string{"requestId", "agentName", "prompt", "workspaceMode"} {
		args := map[string]any{"agentName": "reviewer", "prompt": "review"}
		args[key] = nil
		if decodeHandoff(&handoffInput{}, args) {
			t.Errorf("accepted null %s", key)
		}
	}
}
