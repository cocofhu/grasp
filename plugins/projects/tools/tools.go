// Package tools binds the MCP actions and descriptions owned by the projects plugin.
package tools

import (
	"context"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	projectsmsg "github.com/cocofhu/grasp/plugins/projects/messages"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

type Inputs struct {
	WorkspaceCreate toolapi.Handler `cap:"projects.workspace-create"`
}

func Bind(in Inputs) []toolapi.Tool {
	tool := toolapi.Tool{Name: grants.ToolWorkspaceCreate, Group: toolapi.Base, Call: in.WorkspaceCreate, Metadata: workspaceSpec}
	if tool.Call == nil {
		tool.Metadata = nil
		tool.Call = func(context.Context, toolapi.Invocation) (string, bool) {
			return "workspace tool permission denied", true
		}
	}
	return []toolapi.Tool{tool}
}

func workspaceSpec(l i18n.Tag) map[string]any {
	return map[string]any{"description": i18n.Text(l, projectsmsg.ToolSpecWorkspaceCreate, nil), "inputSchema": workspaceapi.WorkspaceObject(workspaceapi.WorkspaceProperties(), "name")}
}
