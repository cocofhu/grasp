package mcp

import (
	"fmt"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

// ToolInputs starts a fresh, private set of generated provider inputs.
func (h *Host) ToolInputs() ToolInputs { return ToolInputs{} }

// InstallTools validates the entire catalog before publishing it. A failed
// provider leaves no partially registered tools on this transport.
func (h *Host) InstallTools(inputs ToolInputs) (err error) {
	if h.catalog() != nil {
		return fmt.Errorf("MCP tools already installed")
	}
	defer func() {
		if failure := recover(); failure != nil {
			err = fmt.Errorf("MCP providers: %v", failure)
		}
	}()
	compiled := newToolRegistry(h, inputs)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tools != nil {
		return fmt.Errorf("MCP tools already installed")
	}
	h.tools = compiled
	return nil
}

func (h *Host) catalog() *toolregistry.Registry {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.tools
}

func newToolRegistry(host *Host, inputs ToolInputs) *toolregistry.Registry {
	registry := &toolregistry.Registry{}
	selectedTools(host, inputs, func(owner toolapi.ProviderName, tools []toolapi.Tool, declared ...toolapi.ToolName) {
		if len(tools) != len(declared) {
			panic(fmt.Sprintf("MCP tool count differs from plugin %s", owner))
		}
		for i, entry := range tools {
			if entry.Name != declared[i] {
				panic(fmt.Sprintf("plugin %s declares %s but registered %s", owner, declared[i], entry.Name))
			}
		}
		registry.Register(owner, tools)
	})
	registry.Freeze()
	return registry
}
