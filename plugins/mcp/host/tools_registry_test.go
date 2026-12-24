package mcp

import (
	"sort"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

func toolNames(defs []map[string]any) []string {
	out := make([]string, 0, len(defs))
	for _, d := range defs {
		if d == nil {
			continue
		}
		name, _ := d["name"].(string)
		out = append(out, name)
	}
	return out
}

// TestBuiltinToolsDeclaredAndHandled keeps tool declarations and dispatch in
// step: every built-in tool tools/list can carry has exactly one handler, and
// tools dispatched by their own files are never also in the registry.
func TestBuiltinToolsDeclaredAndHandled(t *testing.T) {
	registry := newToolHost(nil).tools
	builtinToolHandlers := make(map[string]toolapi.Handler)
	for _, provider := range registry.Providers() {
		for _, tool := range registry.ProviderTools(provider) {
			if tool.Group == toolapi.Base || tool.Group == toolapi.Conversation {
				builtinToolHandlers[string(tool.Name)] = tool.Call
			}
		}
	}
	declared := map[string]bool{}
	for _, name := range append(toolNames(artifactTools(i18n.ZH)), toolNames([]map[string]any{conversationHistoryTool(i18n.ZH), referenceTool(i18n.ZH)})...) {
		if declared[name] {
			t.Errorf("tool %q declared twice", name)
		}
		declared[name] = true
		if _, ok := builtinToolHandlers[name]; !ok {
			t.Errorf("tool %q is declared but has no handler", name)
		}
	}
	// Called only by the sandbox artifact-upload CLI, so never listed to agents.
	unlisted := map[string]bool{"upload_image_artifact": true}
	var extra []string
	for name := range builtinToolHandlers {
		if !declared[name] && !unlisted[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	if len(extra) > 0 {
		t.Errorf("handlers without a declaration: %s", strings.Join(extra, ", "))
	}
	for _, name := range toolNames(fileTools(i18n.ZH)) {
		if _, ok := builtinToolHandlers[name]; ok {
			t.Errorf("tool %q has its own dispatcher and must not be registered", name)
		}
		if declared[name] {
			t.Errorf("tool %q is declared twice across tool files", name)
		}
	}
}

// TestRunToolUnknownName keeps the unknown-tool error wording.
func TestRunToolUnknownName(t *testing.T) {
	h := newToolHost(nil)
	if msg, isErr := h.runTool(t.Context(), "session-x", "tok", "no_such_tool", nil); !isErr || msg != "unknown tool: no_such_tool" {
		t.Fatalf("got %q isErr=%v", msg, isErr)
	}
}
