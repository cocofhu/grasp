package models

import "github.com/cocofhu/grasp/internal/modelrouting"

// AcpBackend is the coding tool selected for an Agent or chat execution.
//
//grasp:enum
type AcpBackend string

const (
	AcpBackendUnset           AcpBackend = ""
	AcpBackendCursor          AcpBackend = modelrouting.BackendCursor
	AcpBackendClaudeCode      AcpBackend = modelrouting.BackendClaudeCode
	AcpBackendCodeBuddy       AcpBackend = modelrouting.BackendCodeBuddy
	AcpBackendTrae            AcpBackend = modelrouting.BackendTrae
	AcpBackendOpenCode        AcpBackend = modelrouting.BackendOpenCode
	AcpBackendCodex           AcpBackend = modelrouting.BackendCodex
	AcpBackendDeepSeekHarness AcpBackend = modelrouting.BackendDeepSeekHarness
	AcpBackendKimiCode        AcpBackend = modelrouting.BackendKimiCode
)

// ToolCallStatus is the status carried by a tool call in ReactTool, AcpEvent or AcpPart.
//
//grasp:enum
type ToolCallStatus string

const (
	ToolCallStatusUnset      ToolCallStatus = ""
	ToolCallStatusPending    ToolCallStatus = "pending"
	ToolCallStatusInProgress ToolCallStatus = "in_progress"
	ToolCallStatusCompleted  ToolCallStatus = "completed"
	ToolCallStatusFailed     ToolCallStatus = "failed"
	ToolCallStatusCancelled  ToolCallStatus = "cancelled"
	ToolCallStatusRunning    ToolCallStatus = "running"
)

// AcpEventKind identifies a streamed or persisted AcpEvent.
//
//grasp:enum
type AcpEventKind string

const (
	AcpKindMessage  AcpEventKind = "message"
	AcpKindThought  AcpEventKind = "thought"
	AcpKindPlan     AcpEventKind = "plan"
	AcpKindToolCall AcpEventKind = "tool_call"
	AcpKindCommands AcpEventKind = "commands"
	AcpKindSegment  AcpEventKind = "segment"
	AcpKindPrompt   AcpEventKind = "prompt"
	AcpKindTurnEnd  AcpEventKind = "turn_end"
	AcpKindTimeline AcpEventKind = "timeline"
	AcpKindLiveness AcpEventKind = "liveness"
)

// AcpPartKind identifies a step in AcpPart.Kind.
//
//grasp:enum
type AcpPartKind string

const (
	AcpPartThought AcpPartKind = "thought"
	AcpPartMessage AcpPartKind = "message"
	AcpPartTool    AcpPartKind = "tool"
	AcpPartSteer   AcpPartKind = "steer"
)
