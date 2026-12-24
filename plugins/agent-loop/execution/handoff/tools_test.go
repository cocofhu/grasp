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

func TestWorkspaceRejectsInvalidPropertiesBeforeExecution(t *testing.T) {
	// An empty executor makes any lookup or mutation fail this test.
	for _, args := range []map[string]any{
		{"name": "new", "repos": nil},
		{"name": "new", "repos": "main"},
		{"name": "new", "Name": "ambiguous"},
		{"name": "new", "branch": nil},
		{"name": "new", "requestId": nil},
		{"name": "new", "repos": []any{nil}},
		{"name": "new", "repos": []any{map[string]any{}}},
		{"name": "new", "repos": []any{map[string]any{"RepositoryId": "web"}}},
		{"name": "new", "repos": []any{map[string]any{"repositoryId": "web", "required": nil}}},
		{"name": "new", "repos": []any{map[string]any{"repositoryId": "web", "required": "false"}}},
		{"name": "new", "repos": []any{map[string]any{"repositoryId": "web", "Branch": "old", "branch": "new"}}},
		{"name": "new", "repos": []any{map[string]any{"repositoryId": "web", "baseRef": nil}}},
	} {
		if _, err := (Executor{}).Execute(t.Context(), "session", "token", string(grants.WorkspaceToolCreate), args); err == nil {
			t.Errorf("accepted invalid workspace %+v", args)
		}
	}
	for _, key := range []string{"requestId", "agentName", "prompt", "workspaceMode"} {
		args := map[string]any{"agentName": "reviewer", "prompt": "review"}
		args[key] = nil
		if _, err := decodeWorkspaceTool(grants.WorkspaceToolHandoff, args); err == nil {
			t.Errorf("accepted null %s", key)
		}
	}
}

func TestWorkspaceRepositorySelection(t *testing.T) {
	args := map[string]any{"name": "new", "requestId": "retry", "branch": "workspace"}
	inherit, err := decodeWorkspaceTool(grants.WorkspaceToolCreate, args)
	if err != nil || inherit.Create.Repos != nil || inherit.RequestID != "retry" || inherit.Create.Branch != "workspace" {
		t.Fatalf("absent repositories must inherit: %+v, %v", inherit, err)
	}
	args["repos"] = []any{}
	empty, err := decodeWorkspaceTool(grants.WorkspaceToolCreate, args)
	if err != nil || empty.Create.Repos == nil || len(empty.Create.Repos) != 0 {
		t.Fatalf("empty repositories must remain empty: %+v, %v", empty, err)
	}
	args["repos"] = []any{
		map[string]any{"repositoryId": "one", "branch": "checkout", "baseRef": "main", "required": false},
		map[string]any{"repositoryId": "two"},
	}
	in, err := decodeWorkspaceTool(grants.WorkspaceToolCreate, args)
	if err != nil || len(in.Create.Repos) != 2 {
		t.Fatalf("explicit selection: %+v, %v", in, err)
	}
	one, two := in.Create.Repos[0], in.Create.Repos[1]
	if one.RepositoryID != "one" || one.Branch != "checkout" || one.BaseRef != "main" ||
		one.Required == nil || *one.Required || two.RepositoryID != "two" || two.Required != nil {
		t.Fatalf("unexpected repository values: %+v", in.Create.Repos)
	}
}
