// Package toolregtest exercises a tool provider's metadata and action bindings.
package toolregtest

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

type callContextKey struct{}

func Action(t *testing.T, name string) toolapi.Handler {
	return func(ctx context.Context, call toolapi.Invocation) (string, bool) {
		t.Helper()
		if ctx.Value(callContextKey{}) != name || call.SessionID != "fixture-session" || call.Token != "fixture-scope" || call.Arguments["item"] != "sample" {
			t.Errorf("wrong invocation for %s", name)
		}
		return name, true
	}
}

func RunContractTests(t *testing.T, newProvider func() []toolapi.Tool) {
	t.Helper()
	entries := newProvider()
	CheckDeclarations(t, entries)
	for _, tool := range entries {
		ctx := context.WithValue(t.Context(), callContextKey{}, string(tool.Name))
		call := toolapi.Invocation{SessionID: "fixture-session", Token: "fixture-scope", Arguments: map[string]any{"item": "sample"}}
		text, isError := tool.Call(ctx, call)
		if text != string(tool.Name) || !isError {
			t.Fatalf("%q action returned %q, %v", tool.Name, text, isError)
		}
	}
}

func CheckDeclarations(t *testing.T, entries []toolapi.Tool) {
	t.Helper()
	if len(entries) == 0 {
		t.Fatal("provider registered no tools")
	}
	seen := make(map[toolapi.ToolName]bool)
	for _, tool := range entries {
		if tool.Name == "" || seen[tool.Name] || tool.Call == nil {
			t.Fatalf("invalid or duplicate tool registration %q", tool.Name)
		}
		seen[tool.Name] = true
		for _, language := range []lang.Tag{lang.ZH, lang.EN} {
			declaration := tool.Describe(language)
			if tool.Name == "upload_image_artifact" {
				if declaration != nil {
					t.Fatal("the artifact-upload CLI operation is listed to Agents")
				}
				continue
			}
			if declaration["name"] != string(tool.Name) || declaration["description"] == "" || declaration["inputSchema"] == nil {
				t.Fatalf("incomplete %s declaration for %q", language, tool.Name)
			}
		}
	}
}
