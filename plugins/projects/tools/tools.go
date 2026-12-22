// Package tools binds the MCP actions and descriptions owned by the projects plugin.
package tools

import (
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/plugins/mcp/api"
)

type Host interface {
	WorkspaceHandler(string) api.Handler
}
type actions struct {
	WorkspaceCreate api.Handler
}

func Bind(host Host) []api.Tool {
	return declarations(actions{
		WorkspaceCreate: host.WorkspaceHandler("workspace_create"),
	})
}

func declarations(actions actions) []api.Tool {
	return []api.Tool{
		{Name: "workspace_create", Group: api.Base, Call: actions.WorkspaceCreate, Metadata: workspaceSpec},
	}
}
func workspaceSpec(l lang.Tag) map[string]any {
	return map[string]any{"description": prompts.Text(l, prompts.ToolSpecWorkspaceCreate, nil), "inputSchema": conversationwire.WorkspaceObject(conversationwire.WorkspaceProperties(), "name")}
}
