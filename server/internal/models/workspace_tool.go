package models

import "github.com/cocofhu/grasp/internal/agentcapabilities"

// WorkspaceToolKind identifies the two independently grantable workspace tools.
//
//grasp:enum
type WorkspaceToolKind string

const (
	WorkspaceToolCreate  WorkspaceToolKind = agentcapabilities.ToolWorkspaceCreate
	WorkspaceToolHandoff WorkspaceToolKind = agentcapabilities.ToolAgentHandoff
)

// HandoffPromptLimit is the maximum number of Unicode code points in a task.
const HandoffPromptLimit = 2048
