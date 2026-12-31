package mcp

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/i18n"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
)

var updateToolGolden = flag.Bool("update-tools", false, "rewrite testdata/tool_schemas")

func toolSchemaSnapshot(l i18n.Tag) map[string][]map[string]any {
	return map[string][]map[string]any{
		"artifact": artifactTools(l),
		"file":     fileTools(l),
	}
}

// Tool schemas differ between languages only in their descriptions.
func TestToolSchemasMatchGolden(t *testing.T) {
	for _, name := range []string{grantsapi.ToolCreateSession, grantsapi.ToolListSessions, grantsapi.ToolSendMessage, grantsapi.ToolGetMessages} {
		if grantsapi.IsGrantable(name) != plugintest.Selected("agent-loop") {
			t.Fatalf("invalid session grant: %s", name)
		}
	}
	for _, name := range []string{"workspace_create", "list_handoff_targets", "agent_handoff", "share_artifact"} {
		if grantsapi.IsGrantable(name) {
			t.Fatalf("retired MCP tool %s is still grantable", name)
		}
	}
	for _, l := range i18n.Supported {
		got, err := json.MarshalIndent(toolSchemaSnapshot(l), "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		checkToolGolden(t, filepath.Join("testdata", "tool_schemas", string(l)+".json"), got)
	}
	zh, en := withoutDescriptions(toolSchemaSnapshot(i18n.ZH)), withoutDescriptions(toolSchemaSnapshot(i18n.EN))
	if !reflect.DeepEqual(zh, en) {
		t.Error("zh-CN and en tool schemas differ beyond their descriptions")
	}
}

func withoutDescriptions(v any) any {
	switch x := v.(type) {
	case map[string][]map[string]any:
		out := map[string]any{}
		for k, tools := range x {
			out[k] = withoutDescriptions(tools)
		}
		return out
	case []map[string]any:
		out := make([]any, len(x))
		for i, m := range x {
			out[i] = withoutDescriptions(m)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, val := range x {
			if k != "description" {
				out[k] = withoutDescriptions(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = withoutDescriptions(val)
		}
		return out
	}
	return v
}

func checkToolGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	want, err := os.ReadFile(path)
	var entries map[string][]map[string]any
	if err == nil {
		if err := json.Unmarshal(want, &entries); err != nil {
			t.Fatal(err)
		}
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if *updateToolGolden && grantsapi.IsGrantable("get_artifact") {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, updatedToolGoldens(t, got, entries), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	// The base and file groups can have independent optional providers.
	for group, decls := range entries {
		var selected []map[string]any
		for _, decl := range decls {
			if !unselectedTool(decl) {
				selected = append(selected, decl)
			}
		}
		entries[group] = selected
	}
	want, err = json.MarshalIndent(entries, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s differs", path)
	}
}

func unselectedTool(decl map[string]any) bool {
	name, _ := decl["name"].(string)
	return !grantsapi.IsGrantable(name)
}

// Regenerating from the default product must preserve optional providers
// absent from this build, including their relative position in the group.
func updatedToolGoldens(t *testing.T, got []byte, previous map[string][]map[string]any) []byte {
	t.Helper()
	var current map[string][]map[string]any
	if err := json.Unmarshal(got, &current); err != nil {
		t.Fatal(err)
	}
	for group, decls := range previous {
		for i, decl := range decls {
			if unselectedTool(decl) {
				current[group] = slices.Insert(current[group], min(i, len(current[group])), decl)
			}
		}
	}
	next, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return next
}
