package grants

// WorkspaceToolKind identifies the independently grantable workspace tools.
//
//grasp:enum
type WorkspaceToolKind string

const (
	WorkspaceToolCreate  WorkspaceToolKind = ToolWorkspaceCreate
	WorkspaceToolHandoff WorkspaceToolKind = ToolAgentHandoff
	WorkspaceToolTargets WorkspaceToolKind = ToolListHandoffTargets
)

// HandoffPromptLimit is the maximum number of Unicode code points in a task.
const HandoffPromptLimit = 2048
