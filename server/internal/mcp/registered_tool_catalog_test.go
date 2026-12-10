package mcp

import (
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

func pageTools(l lang.Tag) []map[string]any {
	return NewHost(nil).tools.DescribeGroup(toolapi.Pages, l)
}

func liveTools(l lang.Tag) []map[string]any {
	return NewHost(nil).tools.DescribeGroup(toolapi.Live, l)
}

func conversationHistoryTool(l lang.Tag) map[string]any {
	return NewHost(nil).tools.Describe(toolapi.ToolName(toolNameGetHistory), l)
}

func referenceTool(l lang.Tag) map[string]any {
	return NewHost(nil).tools.Describe(toolapi.ToolName(toolNameReadReference), l)
}

func TestProductionToolRegistry(t *testing.T) {
	registry := NewHost(nil).tools
	providers := []toolapi.ProviderName{
		toolapi.Artifacts, toolapi.History, toolapi.Interaction, toolapi.Plans, toolapi.Structured,
		toolapi.Preview, toolapi.Outcome, toolapi.File, toolapi.Page, toolapi.LiveUpdate,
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
	if listable != 40 || callable != 41 {
		t.Fatalf("registry contains %d listable and %d callable tools", listable, callable)
	}
}
