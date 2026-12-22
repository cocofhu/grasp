package mcp

import (
	"encoding/json"
	"flag"
	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
)

var updateToolGolden = flag.Bool("update-tools", false, "rewrite testdata/tool_schemas")

func toolSchemaSnapshot(l lang.Tag) map[string][]map[string]any {
	return map[string][]map[string]any{
		"artifact": artifactTools(l),
		"file":     fileTools(l),
	}
}

// Tool schemas differ between languages only in their descriptions.
func TestToolSchemasMatchGolden(t *testing.T) {
	for _, l := range lang.Supported {
		got, err := json.MarshalIndent(toolSchemaSnapshot(l), "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		checkToolGolden(t, filepath.Join("testdata", "tool_schemas", string(l)+".json"), got)
	}
	zh, en := withoutDescriptions(toolSchemaSnapshot(lang.ZH)), withoutDescriptions(toolSchemaSnapshot(lang.EN))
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
	if *updateToolGolden && agentcapabilities.IsGrantable("read_artifact") {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err == nil && !agentcapabilities.IsGrantable("read_artifact") {
		var entries map[string][]map[string]any
		if err := json.Unmarshal(want, &entries); err != nil {
			t.Fatal(err)
		}
		for group, decls := range entries {
			entries[group] = nil
			for _, decl := range decls {
				if name, _ := decl["name"].(string); agentcapabilities.IsGrantable(name) {
					entries[group] = append(entries[group], decl)
				}
			}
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
