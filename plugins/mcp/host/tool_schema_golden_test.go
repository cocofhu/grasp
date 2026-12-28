package mcp

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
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
	if grantsapi.IsGrantable(grantsapi.ToolAgentHandoff) != plugintest.Selected("agent-loop") {
		t.Fatal("handoff grant disagrees with the selected agent-loop provider")
	}
	if grantsapi.IsGrantable(grantsapi.ToolShareArtifact) != plugintest.Selected("artifact") {
		t.Fatal("sharing grant disagrees with the selected artifact provider")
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
	if *updateToolGolden && grantsapi.IsGrantable("read_artifact") {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err == nil && !grantsapi.IsGrantable("read_artifact") {
		var entries map[string][]map[string]any
		if err := json.Unmarshal(want, &entries); err != nil {
			t.Fatal(err)
		}
		for group, decls := range entries {
			entries[group] = selectedToolGoldens(t, path, decls)
		}
		want, err = json.MarshalIndent(entries, "", "  ")
	}
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s differs", path)
	}
}

// Only the handoff contract changes shape when Artifact is removed. Keep
// its task-only description and complete schema in independent fixtures.
// Every other installed tool still has to match the full golden exactly.
func selectedToolGoldens(t *testing.T, path string, decls []map[string]any) []map[string]any {
	t.Helper()
	var selected []map[string]any
	for _, decl := range decls {
		name, _ := decl["name"].(string)
		if !grantsapi.IsGrantable(name) {
			continue
		}
		if name == grantsapi.ToolAgentHandoff && !plugintest.Selected("artifact") {
			file := filepath.Join(filepath.Dir(path), "task-only-handoff", filepath.Base(path))
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var taskOnly map[string]any
			if err := json.Unmarshal(data, &taskOnly); err != nil {
				t.Fatal(err)
			}
			decl = taskOnly
		}
		selected = append(selected, decl)
	}
	return selected
}
