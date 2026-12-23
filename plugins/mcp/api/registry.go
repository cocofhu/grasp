// Package api assembles the selected providers into the MCP invocation registry.
package api

import (
	"slices"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/kernel/registry"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

// Registry is assembled once by the module. Each group retains registration order.
type Registry struct {
	byName     registry.Table[toolapi.ToolName, toolapi.Tool]
	byGroup    map[toolapi.Group][]toolapi.Tool
	byProvider registry.Table[toolapi.ProviderName, []toolapi.Tool]
}

func (r *Registry) Register(name toolapi.ProviderName, entries []toolapi.Tool) {
	if err := r.byProvider.Add(string(name), name, slices.Clone(entries)); err != nil {
		panic(err)
	}
	if r.byGroup == nil {
		r.byGroup = make(map[toolapi.Group][]toolapi.Tool)
	}
	for _, entry := range entries {
		if entry.Call == nil {
			panic("missing handler for MCP tool: " + string(entry.Name))
		}
		if err := r.byName.Add(string(name), entry.Name, entry); err != nil {
			panic(err)
		}
		if entry.Metadata != nil {
			r.byGroup[entry.Group] = append(r.byGroup[entry.Group], entry)
		}
	}
}

// Freeze publishes the same immutable catalog to listing and invocation.
func (r *Registry) Freeze() {
	r.byName.Freeze()
	r.byProvider.Freeze()
}

func (r *Registry) Lookup(name toolapi.ToolName) (toolapi.Tool, bool) {
	return r.byName.Lookup(name)
}

func (r *Registry) Group(group toolapi.Group) []toolapi.Tool {
	return slices.Clone(r.byGroup[group])
}

func (r *Registry) Providers() []toolapi.ProviderName {
	return r.byProvider.Keys()
}

func (r *Registry) ProviderTools(name toolapi.ProviderName) []toolapi.Tool {
	tools, _ := r.byProvider.Lookup(name)
	return slices.Clone(tools)
}

func (r *Registry) Describe(name toolapi.ToolName, l lang.Tag) map[string]any {
	tool, _ := r.Lookup(name)
	return tool.Describe(l)
}

func (r *Registry) DescribeGroup(group toolapi.Group, l lang.Tag) []map[string]any {
	var out []map[string]any
	for _, tool := range r.byGroup[group] {
		out = append(out, tool.Describe(l))
	}
	return out
}
