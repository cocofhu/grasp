package handoff

import (
	"encoding/json"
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

func TestHandoffDestinationAndVersions(t *testing.T) {
	version := map[string]any{"artifactId": "file", "revision": json.Number("2")}
	for _, args := range []map[string]any{
		{}, {"agentName": "a", "targetSessionId": "b"}, {"agentName": "", "targetSessionId": "b"},
		{"agentName": "a", "targetSessionId": ""}, {"targetSessionId": nil}, {"targetSessionId": " b"},
		{"targetSessionId": "b", "workspaceMode": "inherit"}, {"targetSessionId": "b", "workspaceMode": "isolated"},
		{"targetSessionId": "b", "sourceSessionId": "a"}, {"targetSessionId": "b", "projectId": "other"},
	} {
		args["prompt"] = "review"
		if decodeHandoff(&handoffInput{}, args) {
			t.Errorf("accepted destination %+v", args)
		}
	}
	args := map[string]any{"targetSessionId": "b", "prompt": "review"}
	for _, bad := range []any{
		nil, []any{}, []any{nil}, []any{version, version}, make([]any, grants.HandoffArtifactLimit+1),
		[]any{map[string]any{"artifactId": "file"}}, []any{map[string]any{"artifactId": "file", "revision": "2"}},
		[]any{map[string]any{"artifactId": "file", "revision": json.Number("0")}},
		[]any{map[string]any{"artifactId": "file", "revision": json.Number("1.1")}},
		[]any{map[string]any{"artifactId": "file", "revision": json.Number("2"), "path": "other"}},
	} {
		args["artifacts"] = bad
		if decodeHandoff(&handoffInput{}, args) {
			t.Errorf("accepted versions %+v", bad)
		}
	}
	args["artifacts"] = []any{version}
	var in handoffInput
	if !decodeHandoff(&in, args) || in.TargetSessionID != "b" || len(in.Artifacts) != 1 || in.Artifacts[0].ID != "file" || in.Artifacts[0].Revision != 2 {
		t.Fatalf("wrong target or versions: %+v", in)
	}
}
