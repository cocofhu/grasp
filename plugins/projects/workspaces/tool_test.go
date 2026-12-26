package projects

import (
	"strings"
	"testing"
)

func TestWorkspaceRejectsInvalidPropertiesBeforeExecution(t *testing.T) {
	for _, args := range []map[string]any{
		{"name": "new", "repos": nil},
		{"name": "new", "repos": "main"},
		{"name": "new", "Name": "ambiguous"},
		{"name": "new", "branch": nil},
		{"name": "new", "requestId": nil},
		{"name": "new", "requestId": " "},
		{"name": "new", "requestId": strings.Repeat("a", 129)},
		{"name": "new", "repos": []any{nil}},
		{"name": "new", "repos": []any{map[string]any{}}},
		{"name": "new", "repos": []any{map[string]any{"RepositoryId": "web"}}},
		{"name": "new", "repos": []any{map[string]any{"repositoryId": "web", "required": nil}}},
		{"name": "new", "repos": []any{map[string]any{"repositoryId": "web", "required": "false"}}},
		{"name": "new", "repos": []any{map[string]any{"repositoryId": "web", "Branch": "old", "branch": "new"}}},
		{"name": "new", "repos": []any{map[string]any{"repositoryId": "web", "baseRef": nil}}},
	} {
		if _, ok := decodeCreate(args); ok {
			t.Errorf("accepted invalid workspace %+v", args)
		}
	}
}

func TestWorkspaceRepositorySelection(t *testing.T) {
	args := map[string]any{"name": "new", "requestId": "retry", "branch": "workspace"}
	inherit, ok := decodeCreate(args)
	if !ok || inherit.Repos != nil || inherit.RequestID != "retry" || inherit.Branch != "workspace" {
		t.Fatalf("absent repositories must inherit: %+v", inherit)
	}
	args["repos"] = []any{}
	empty, ok := decodeCreate(args)
	if !ok || empty.Repos == nil || len(empty.Repos) != 0 {
		t.Fatalf("empty repositories must remain empty: %+v", empty)
	}
	args["repos"] = []any{
		map[string]any{"repositoryId": "one", "branch": "checkout", "baseRef": "main", "required": false},
		map[string]any{"repositoryId": "two"},
	}
	in, ok := decodeCreate(args)
	if !ok || len(in.Repos) != 2 {
		t.Fatalf("explicit selection: %+v", in)
	}
	one, two := in.Repos[0], in.Repos[1]
	if one.RepositoryID != "one" || one.Branch != "checkout" || one.BaseRef != "main" ||
		one.Required == nil || *one.Required || two.RepositoryID != "two" || two.Required != nil {
		t.Fatalf("unexpected repository values: %+v", in.Repos)
	}
}
