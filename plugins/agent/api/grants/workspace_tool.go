package grants

// WorkspaceToolKind identifies current session tools and retired audit names.
//
//grasp:enum
type WorkspaceToolKind string

const (
	WorkspaceToolCreateSession WorkspaceToolKind = ToolCreateSession
	WorkspaceToolListSessions  WorkspaceToolKind = ToolListSessions
	WorkspaceToolSendMessage   WorkspaceToolKind = ToolSendMessage
	WorkspaceToolGetMessages   WorkspaceToolKind = ToolGetMessages

	// Historical names remain identifiable but are never grantable.
	WorkspaceToolCreate  WorkspaceToolKind = ToolWorkspaceCreate
	WorkspaceToolHandoff WorkspaceToolKind = ToolAgentHandoff
	WorkspaceToolTargets WorkspaceToolKind = ToolListHandoffTargets
	WorkspaceToolShare   WorkspaceToolKind = ToolShareArtifact
)

// HandoffPromptLimit is the maximum number of Unicode code points in a message.
const HandoffPromptLimit = 2048

// Deprecated: HandoffArtifactLimit described the retired handoff request.
// send_message accepts text only.
const HandoffArtifactLimit = 16
