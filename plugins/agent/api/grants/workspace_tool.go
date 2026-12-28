package grants

// WorkspaceToolKind identifies the independently grantable workspace tools.
//
//grasp:enum
type WorkspaceToolKind string

const (
	WorkspaceToolCreate  WorkspaceToolKind = ToolWorkspaceCreate
	WorkspaceToolHandoff WorkspaceToolKind = ToolAgentHandoff
	WorkspaceToolTargets WorkspaceToolKind = ToolListHandoffTargets
	WorkspaceToolShare   WorkspaceToolKind = ToolShareArtifact
)

// HandoffPromptLimit is the maximum number of Unicode code points in a task.
const HandoffPromptLimit = 2048

// HandoffArtifactLimit bounds the version metadata and grants per admission.
const HandoffArtifactLimit = 16
