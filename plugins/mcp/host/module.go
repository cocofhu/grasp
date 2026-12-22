package mcp

import (
	"fmt"

	toolapi "github.com/cocofhu/grasp/plugins/mcp/api"
)

func newToolRegistry(host *Host) *toolapi.Registry {
	registry := &toolapi.Registry{}
	selectedTools(host, func(owner toolapi.ProviderName, tools []toolapi.Tool, declared ...toolapi.ToolName) {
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
