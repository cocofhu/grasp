package mcp

import (
	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/plugintest"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	toolapi "github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/toolregtest"
)

func artifactTools(l lang.Tag) []map[string]any {
	return NewHost(nil).tools.DescribeGroup(toolapi.Base, l)
}

func fileTools(l lang.Tag) []map[string]any {
	return NewHost(nil).tools.DescribeGroup(toolapi.Files, l)
}

// Conversation's negative capability contract also checks the retired tool name.
const liveUpdateTool = "live_update"

func conversationHistoryTool(l lang.Tag) map[string]any {
	return NewHost(nil).tools.Describe(toolapi.ToolName(toolNameGetHistory), l)
}

func referenceTool(l lang.Tag) map[string]any {
	return NewHost(nil).tools.Describe(toolapi.ToolName(toolNameReadReference), l)
}

func TestProductionToolRegistry(t *testing.T) {
	registry := NewHost(nil).tools
	providers := []toolapi.ProviderName{
		toolapi.Workspaces, toolapi.Artifacts, toolapi.History, toolapi.Interaction,
		toolapi.Preview, toolapi.File,
	}
	if !plugintest.Selected("artifact") {
		providers = slices.DeleteFunc(providers, func(name toolapi.ProviderName) bool { return name == toolapi.Artifacts || name == toolapi.File })
	}
	if got := registry.Providers(); !slices.Equal(got, providers) {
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
				if tool.Describe(lang.EN) != nil {
					listable++
				}
				callable++
			}
		})
	}
	want := agentcapabilities.GrantableTools()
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
	h := NewHost(&memStore{})
	id := "profile"
	token := grantScope(h, id)
	h.SetConversationHistoryProvider(&referenceFake{})
	for owner, names := range map[string][]string{
		"reference": {"read_reference"},
		"artifact":  {"read_artifact", "list_artifacts", "write_artifact", "set_artifact_preview", "send_artifact", "upload_file_artifact", "upload_image_artifact", "send_file"},
	} {
		for _, name := range names {
			grant := &agentcapabilities.AgentCapabilities{Tools: []string{name}}
			_, bound := h.tools.Lookup(toolapi.ToolName(name))
			if enabled := plugintest.Selected(owner); bound != enabled || (agentcapabilities.Validate("profile", grant) == nil) != enabled {
				t.Fatalf("tool %s bound=%v selected=%v", name, bound, enabled)
			}
			if bound {
				continue
			}
			h.SetActiveSession(id, grant, lang.EN)
			if got := h.listedTools(id); len(got) != 0 {
				t.Fatalf("disabled %s visible in %v", name, got)
			}
			if msg, failed := h.runTool(id, token, name, nil); !failed || msg != "unknown tool: "+name {
				t.Fatalf("disabled %s dispatched: %q", name, msg)
			}
		}
	}
}
