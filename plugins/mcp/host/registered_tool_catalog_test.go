package mcp

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/i18n"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

func describeGroup(group toolapi.Group, l i18n.Tag) []map[string]any {
	var out []map[string]any
	for _, tool := range newToolHost(nil).tools.Group(group) {
		out = append(out, tool.Describe(l))
	}
	return out
}

func artifactTools(l i18n.Tag) []map[string]any {
	return describeGroup(toolapi.Base, l)
}

func fileTools(l i18n.Tag) []map[string]any {
	return describeGroup(toolapi.Files, l)
}

// Conversation's negative capability contract also checks the retired tool name.
const liveUpdateTool = "live_update"

func conversationHistoryTool(l i18n.Tag) map[string]any {
	tool, _ := newToolHost(nil).tools.Lookup(toolapi.ToolName(toolNameGetHistory))
	return tool.Describe(l)
}

func referenceTool(l i18n.Tag) map[string]any {
	tool, _ := newToolHost(nil).tools.Lookup(toolapi.ToolName(toolNameReadReference))
	return tool.Describe(l)
}

func selectedToolProviders(t *testing.T) []toolapi.ProviderName {
	t.Helper()
	const root = "../../.."
	dirs, err := buildmanifest.ServerPluginDirs(root)
	if err != nil {
		t.Fatal(err)
	}
	var providers []toolapi.ProviderName
	for _, dir := range dirs {
		id := filepath.Base(dir)
		if !plugintest.Selected(id) {
			continue
		}
		plugin, err := buildmanifest.ReadPlugin(root, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(plugin.Tools) > 0 {
			providers = append(providers, toolapi.ProviderName(id))
		}
	}
	return providers
}

func TestPreviewToolOwnershipAndDiscovery(t *testing.T) {
	host := newToolHost(nil)
	tools := host.tools.ProviderTools("preview")
	if len(tools) != 1 || tools[0].Name != grantsapi.ToolSetPreview || !slices.Contains(grantsapi.PresetTools(), grantsapi.ToolSetPreview) {
		t.Fatalf("preview provider or preset missing: %+v", tools)
	}
	for _, caps := range []*grantsapi.AgentCapabilities{capsPreview, capsPlain, capsClarify} {
		host.SetActiveSession("chat", caps)
		names := toolNames(host.listedTools("chat"))
		if slices.Contains(names, grantsapi.ToolSetPreview) != caps.CanPreview() {
			t.Fatalf("preview grant %v: listed %v", caps.Tools, names)
		}
	}
}

func TestProductionToolRegistry(t *testing.T) {
	registry := newToolHost(nil).tools
	providers := selectedToolProviders(t)
	for _, id := range []string{"projects", "conversation", "agent-loop", "artifact", "reference"} {
		if (plugintest.Selected(id) || id == "projects" || id == "conversation" || id == "agent-loop") && !slices.Contains(providers, toolapi.ProviderName(id)) {
			t.Errorf("missing built-in provider %s", id)
		}
	}
	// The profile determines registration order. Check exact membership,
	// including duplicate registrations, independently of that order.
	got := slices.Clone(registry.Providers())
	slices.Sort(got)
	slices.Sort(providers)
	if !slices.Equal(got, providers) {
		t.Fatalf("registered providers = %v, want %v", got, providers)
	}
	listable, callable := 0, 0
	for _, provider := range providers {
		t.Run(string(provider), func(t *testing.T) {
			entries := registry.ProviderTools(provider)
			toolregtest.CheckDeclarations(t, entries)
			for _, tool := range entries {
				bound, ok := registry.Lookup(tool.Name)
				if !ok || bound.Call == nil || bound.Group != tool.Group {
					t.Fatalf("provider %s: no production binding for %q", provider, tool.Name)
				}
				if tool.Describe(i18n.EN) != nil {
					listable++
				}
				callable++
			}
		})
	}
	want := grantsapi.GrantableTools()
	for _, name := range want {
		if _, ok := registry.Lookup(toolapi.ToolName(name)); !ok {
			t.Errorf("grant %q has no registered handler", name)
		}
	}
	listed := len(want)
	if plugintest.Selected("artifact") {
		listed--
	}
	if listable != listed || callable != len(want) {
		t.Fatalf("registry contains %d listable and %d callable tools", listable, callable)
	}
}

func TestDeselectedToolsAreUnavailableEvenWithAnExplicitGrant(t *testing.T) {
	h := newToolHost(&memStore{})
	id := "profile"
	token := grantScope(h, id)
	for owner, names := range map[string][]string{
		"reference": {"read_reference"},
		"artifact":  {"read_artifact", "list_artifacts", "write_artifact", "pin_artifact", "send_artifact", "upload_file_artifact", "upload_image_artifact", "send_file"},
	} {
		for _, name := range names {
			grant := &grantsapi.AgentCapabilities{Tools: []string{name}}
			_, bound := h.tools.Lookup(toolapi.ToolName(name))
			if enabled := plugintest.Selected(owner); bound != enabled || (grantsapi.Validate("profile", grant) == nil) != enabled {
				t.Fatalf("tool %s bound=%v selected=%v", name, bound, enabled)
			}
			if bound {
				continue
			}
			h.SetActiveSession(id, grant)
			if got := h.listedTools(id); len(got) != 0 {
				t.Fatalf("disabled %s visible in %v", name, got)
			}
			if msg, failed := h.runTool(t.Context(), id, token, name, nil); !failed || msg != "unknown tool: "+name {
				t.Fatalf("disabled %s dispatched: %q", name, msg)
			}
		}
	}
}
