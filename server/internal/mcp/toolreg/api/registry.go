// Package api defines the declarations and actions of registered MCP tools.
package api

import (
	"context"
	"slices"

	"github.com/cocofhu/grasp/internal/lang"
)

type Group uint8

const (
	Base Group = iota
	Files
	Conversation
	Pages
	Live
)

// ProviderName identifies one family of tools in the composition root.
//
//grasp:enum
type ProviderName string

const (
	Artifacts   ProviderName = "artifact"
	History     ProviderName = "history"
	Interaction ProviderName = "interaction"
	Plans       ProviderName = "plan"
	Structured  ProviderName = "structured"
	Preview     ProviderName = "preview"
	Outcome     ProviderName = "outcome"
	File        ProviderName = "file"
	Page        ProviderName = "page"
	LiveUpdate  ProviderName = "live"
)

// ToolName identifies an entry. Incoming protocol names can be unregistered.
type ToolName string

type Invocation struct {
	RunID     string
	Token     string
	Arguments map[string]any
}

type Handler func(ctx context.Context, call Invocation) (text string, isError bool)

type Metadata func(lang.Tag) map[string]any

type Tool struct {
	Name         ToolName
	Group        Group
	WorkflowOnly bool
	Metadata     Metadata
	Call         Handler
}

// Describe builds the protocol declaration for a listed tool.
func (t Tool) Describe(l lang.Tag) map[string]any {
	if t.Metadata == nil {
		return nil
	}
	metadata := t.Metadata(l)
	metadata["name"] = string(t.Name)
	return metadata
}

// Registry is assembled once by the module. Each group retains registration order.
type Registry struct {
	byName     map[ToolName]Tool
	byGroup    map[Group][]Tool
	byProvider map[ProviderName][]Tool
	providers  []ProviderName
}

func (r *Registry) Register(name ProviderName, entries []Tool) {
	if r.byName == nil {
		r.byName = make(map[ToolName]Tool)
		r.byGroup = make(map[Group][]Tool)
		r.byProvider = make(map[ProviderName][]Tool)
	}
	if _, exists := r.byProvider[name]; exists {
		panic("MCP tool provider is already registered: " + string(name))
	}
	for _, entry := range entries {
		if _, exists := r.byName[entry.Name]; exists || entry.Name == "" || entry.Call == nil {
			panic("invalid or duplicate MCP tool registration: " + string(entry.Name))
		}
		r.byName[entry.Name] = entry
		if entry.Metadata != nil {
			r.byGroup[entry.Group] = append(r.byGroup[entry.Group], entry)
		}
	}
	r.providers = append(r.providers, name)
	r.byProvider[name] = slices.Clone(entries)
}

func (r *Registry) Lookup(name ToolName) (Tool, bool) {
	entry, ok := r.byName[name]
	return entry, ok
}

func (r *Registry) Group(group Group) []Tool {
	return slices.Clone(r.byGroup[group])
}

func (r *Registry) Providers() []ProviderName {
	return slices.Clone(r.providers)
}

func (r *Registry) ProviderTools(name ProviderName) []Tool {
	return slices.Clone(r.byProvider[name])
}

func (r *Registry) Describe(name ToolName, l lang.Tag) map[string]any {
	return r.byName[name].Describe(l)
}

func (r *Registry) DescribeGroup(group Group, l lang.Tag) []map[string]any {
	var out []map[string]any
	for _, tool := range r.byGroup[group] {
		out = append(out, tool.Describe(l))
	}
	return out
}
