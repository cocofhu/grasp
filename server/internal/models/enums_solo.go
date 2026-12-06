package models

// SoloStatus is the lifecycle state in SoloSession.Status.
//
//grasp:enum
type SoloStatus string

const (
	SoloStatusStarting SoloStatus = "starting"
	SoloStatusRunning  SoloStatus = "running"
	SoloStatusClosed   SoloStatus = "closed"
	SoloStatusError    SoloStatus = "error"
	// Stopping archives the workspace, then stops the sandbox. Stopped holds
	// no compute; Resume starts the same sandbox or restores the archive.
	SoloStatusStopping SoloStatus = "stopping"
	SoloStatusStopped  SoloStatus = "stopped"
)

// SoloMessageStatus records a turn result or a system command in SoloMessage.Status.
//
//grasp:enum
type SoloMessageStatus string

const (
	SoloMessageStatusUnset          SoloMessageStatus = ""
	SoloMessageStatusOK             SoloMessageStatus = "ok"
	SoloMessageStatusFailed         SoloMessageStatus = "failed"
	SoloMessageStatusStopped        SoloMessageStatus = "stopped"
	SoloMessageStatusContextNew     SoloMessageStatus = "context_new"
	SoloMessageStatusContextCompact SoloMessageStatus = "context_compact"
)

// SoloMessageRole is the speaker in SoloMessage.Role.
//
//grasp:enum
type SoloMessageRole string

const (
	SoloMessageRoleUser      SoloMessageRole = "user"
	SoloMessageRoleAssistant SoloMessageRole = "assistant"
	SoloMessageRoleSystem    SoloMessageRole = "system"
)

// ReferenceKind identifies the target of a MessageReference or RunReference.
//
//grasp:enum
type ReferenceKind string

const (
	ReferenceKindUnset            ReferenceKind = ""
	ReferenceKindSolo             ReferenceKind = "solo"
	ReferenceKindGitHubIssue      ReferenceKind = "github_issue"
	ReferenceKindGitHubPR         ReferenceKind = "github_pr"
	ReferenceKindGitHubDiscussion ReferenceKind = "github_discussion"
	ReferenceKindArtifact         ReferenceKind = "artifact"
)

// ReferenceAccess records the access check in MessageReference.Access.
//
//grasp:enum
type ReferenceAccess string

const (
	ReferenceAccessUnset     ReferenceAccess = ""
	ReferenceAccessOK        ReferenceAccess = "ok"
	ReferenceAccessDenied    ReferenceAccess = "denied"
	ReferenceAccessUnchecked ReferenceAccess = "unchecked"
)

// ReferenceState records the external GitHub state in MessageReference.State.
//
//grasp:enum
type ReferenceState string

const (
	ReferenceStateUnset  ReferenceState = ""
	ReferenceStateOpen   ReferenceState = "open"
	ReferenceStateClosed ReferenceState = "closed"
	ReferenceStateMerged ReferenceState = "merged"
)
