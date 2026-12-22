// Package api defines the declarations and actions of registered MCP tools.
package api

import (
	"context"
	"slices"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/kernel/registry"
)

type Group uint8

const (
	Base Group = iota
	Files
	Conversation
)

// ProviderName is the ID of the owning build plugin.
type ProviderName string

// ToolName identifies an entry. Incoming protocol names can be unregistered.
type ToolName string

type Invocation struct {
	SessionID string
	Token     string
	Arguments map[string]any
}

type Handler func(ctx context.Context, call Invocation) (text string, isError bool)

type Metadata func(lang.Tag) map[string]any

type Tool struct {
	// OmitBody replaces a successful payload with its type and byte count in audit records.
	OmitBody string
	Name     ToolName
	Group    Group
	Metadata Metadata
	Call     Handler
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
	byName     registry.Table[ToolName, Tool]
	byGroup    map[Group][]Tool
	byProvider registry.Table[ProviderName, []Tool]
}

func (r *Registry) Register(name ProviderName, entries []Tool) {
	if err := r.byProvider.Add(string(name), name, slices.Clone(entries)); err != nil {
		panic(err)
	}
	if r.byGroup == nil {
		r.byGroup = make(map[Group][]Tool)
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

func (r *Registry) Lookup(name ToolName) (Tool, bool) {
	return r.byName.Lookup(name)
}

func (r *Registry) Group(group Group) []Tool {
	return slices.Clone(r.byGroup[group])
}

func (r *Registry) Providers() []ProviderName {
	return r.byProvider.Keys()
}

func (r *Registry) ProviderTools(name ProviderName) []Tool {
	tools, _ := r.byProvider.Lookup(name)
	return slices.Clone(tools)
}

func (r *Registry) Describe(name ToolName, l lang.Tag) map[string]any {
	tool, _ := r.Lookup(name)
	return tool.Describe(l)
}

func (r *Registry) DescribeGroup(group Group, l lang.Tag) []map[string]any {
	var out []map[string]any
	for _, tool := range r.byGroup[group] {
		out = append(out, tool.Describe(l))
	}
	return out
}

func Bind(call func(sessionID, token string, args map[string]any) (string, bool)) Handler {
	return func(_ context.Context, invocation Invocation) (string, bool) {
		return call(invocation.SessionID, invocation.Token, invocation.Arguments)
	}
}

func BindNamed(call func(sessionID, token, name string, args map[string]any) (string, bool), name ToolName) Handler {
	return func(_ context.Context, invocation Invocation) (string, bool) {
		return call(invocation.SessionID, invocation.Token, string(name), invocation.Arguments)
	}
}
