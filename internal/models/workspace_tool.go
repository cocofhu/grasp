package models

import "github.com/cocofhu/grasp/plugins/agent/api/grants"

// WorkspaceToolKind identifies the two independently grantable workspace tools.
//
//grasp:enum
type WorkspaceToolKind string

const (
	WorkspaceToolCreate  WorkspaceToolKind = grants.ToolWorkspaceCreate
	WorkspaceToolHandoff WorkspaceToolKind = grants.ToolAgentHandoff
)

// HandoffPromptLimit is the maximum number of Unicode code points in a task.
const HandoffPromptLimit = 2048
