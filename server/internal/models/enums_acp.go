package models

import "github.com/cocofhu/grasp/internal/modelrouting"

// AcpBackend is the coding tool selected for an Agent or chat execution.
type AcpBackend = modelrouting.Backend

const (
	AcpBackendUnset           = modelrouting.BackendUnset
	AcpBackendCursor          = modelrouting.BackendCursor
	AcpBackendClaudeCode      = modelrouting.BackendClaudeCode
	AcpBackendCodeBuddy       = modelrouting.BackendCodeBuddy
	AcpBackendTrae            = modelrouting.BackendTrae
	AcpBackendOpenCode        = modelrouting.BackendOpenCode
	AcpBackendCodex           = modelrouting.BackendCodex
	AcpBackendDeepSeekHarness = modelrouting.BackendDeepSeekHarness
	AcpBackendKimiCode        = modelrouting.BackendKimiCode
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
