// Package tools binds the MCP actions and descriptions owned by the projects plugin.
package tools

import (
	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	projectsmsg "github.com/cocofhu/grasp/plugins/projects/messages"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

type Host interface {
	WorkspaceHandler(string) toolapi.Handler
}
type actions struct {
	WorkspaceCreate toolapi.Handler
}

func Bind(host Host) []toolapi.Tool {
	return declarations(actions{
		WorkspaceCreate: host.WorkspaceHandler("workspace_create"),
	})
}

func declarations(actions actions) []toolapi.Tool {
	return []toolapi.Tool{
		{Name: "workspace_create", Group: toolapi.Base, Call: actions.WorkspaceCreate, Metadata: workspaceSpec},
	}
}
func workspaceSpec(l i18n.Tag) map[string]any {
	return map[string]any{"description": i18n.Text(l, projectsmsg.ToolSpecWorkspaceCreate, nil), "inputSchema": workspaceapi.WorkspaceObject(workspaceapi.WorkspaceProperties(), "name")}
}
