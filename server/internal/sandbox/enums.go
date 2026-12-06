package sandbox

// bridgeOp is an operation code read from the ACP bridge envelope.
//
//grasp:enum
type bridgeOp string

const (
	bridgeOpUnset      bridgeOp = ""
	bridgeOpConnected  bridgeOp = "connected"
	bridgeOpError      bridgeOp = "error"
	bridgeOpEvent      bridgeOp = "event"
	bridgeOpLiveness   bridgeOp = "liveness"
	bridgeOpSteerAck   bridgeOp = "steer_ack"
	bridgeOpQueueState bridgeOp = "queue_state"
	bridgeOpCancelAck  bridgeOp = "cancel_ack"
)

// bridgeEventType identifies the event inside the ACP bridge envelope.
//
//grasp:enum
type bridgeEventType string

const (
	bridgeEventUnset         bridgeEventType = ""
	bridgeEventPromptBegin   bridgeEventType = "prompt_begin"
	bridgeEventPromptDone    bridgeEventType = "prompt_done"
	bridgeEventTurnSegment   bridgeEventType = "turn_segment"
	bridgeEventErrorText     bridgeEventType = "error_text"
	bridgeEventUserSteer     bridgeEventType = "user_steer"
	bridgeEventSessionUpdate bridgeEventType = "session_update"
)

// cancelAckStatus names the cancellation acknowledgments that terminate a queued turn.
//
//grasp:enum
type cancelAckStatus string

const (
	cancelAckRemoved cancelAckStatus = "removed"
	cancelAckUnknown cancelAckStatus = "unknown"
)

// ACPSessionUpdate identifies a recognized ACP session update after normalization.
//
//grasp:enum
type ACPSessionUpdate string

const (
	acpUpdateUnset                ACPSessionUpdate = ""
	acpUpdateToolCall             ACPSessionUpdate = "tool_call"
	acpUpdateToolCallUpdate       ACPSessionUpdate = "tool_call_update"
	acpUpdateToolCallLegacy       ACPSessionUpdate = "toolcall"
	acpUpdateToolCallUpdateLegacy ACPSessionUpdate = "toolcall_update"
	acpUpdateMCPToolCall          ACPSessionUpdate = "mcp_tool_call"
	acpUpdateMCPToolCallUpdate    ACPSessionUpdate = "mcp_tool_call_update"
	acpUpdateMessage              ACPSessionUpdate = "agent_message_chunk"
	acpUpdateThought              ACPSessionUpdate = "agent_thought_chunk"
	acpUpdatePlan                 ACPSessionUpdate = "plan"
	acpUpdateCommands             ACPSessionUpdate = "available_commands_update"
	acpUpdateMode                 ACPSessionUpdate = "current_mode_update"
	acpUpdateSessionInfo          ACPSessionUpdate = "session_info_update"
)

// ACPStopReason names stop reasons interpreted by the server; other bridge values pass through.
//
//grasp:enum
type ACPStopReason string

const (
	ACPStopUnset      ACPStopReason = ""
	ACPStopEndTurn    ACPStopReason = "end_turn"
	acpStopFailed     ACPStopReason = "failed"
	ACPStopRefusal    ACPStopReason = "refusal"
	acpStopCancelled  ACPStopReason = "cancelled"
	stopReasonTimeout ACPStopReason = "timeout"
	stopReasonStuck   ACPStopReason = "stuck"
)

// acpPlanStatus identifies plan entry statuses and their legacy aliases.
//
//grasp:enum
type acpPlanStatus string

const (
	acpPlanUnset            acpPlanStatus = ""
	acpPlanPending          acpPlanStatus = "pending"
	acpPlanInProgress       acpPlanStatus = "in_progress"
	acpPlanCompleted        acpPlanStatus = "completed"
	acpPlanCancelled        acpPlanStatus = "cancelled"
	acpPlanInProgressLegacy acpPlanStatus = "in-progress"
	acpPlanRunning          acpPlanStatus = "running"
	acpPlanExecuting        acpPlanStatus = "executing"
	acpPlanComplete         acpPlanStatus = "complete"
	acpPlanSuccess          acpPlanStatus = "success"
	acpPlanDone             acpPlanStatus = "done"
	acpPlanCanceledLegacy   acpPlanStatus = "canceled"
)

// Driver identifies a sandbox gateway driver known to the server.
//
//grasp:enum
type Driver string

const (
	DriverE2B        Driver = "e2b"
	DriverDocker     Driver = "docker"
	DriverKubernetes Driver = "kubernetes"
)

// runtimeManifestField identifies the keys the server reads from a sandbox runtime manifest.
//
//grasp:enum
type runtimeManifestField string

const (
	manifestVersion  runtimeManifestField = "version"
	manifestArch     runtimeManifestField = "arch"
	manifestMinImage runtimeManifestField = "min_image"
)

// ChangeVCS indicates how repositories are represented in a sandbox change report.
//
//grasp:enum
type ChangeVCS string

const (
	ChangeVCSUnset ChangeVCS = ""
	ChangeVCSGit   ChangeVCS = "git"
	ChangeVCSNone  ChangeVCS = "none"
	ChangeVCSMulti ChangeVCS = "multi"
)

// ChangedFileStatus describes a path change in a sandbox change report.
//
//grasp:enum
type ChangedFileStatus string

const (
	ChangedFileUnset      ChangedFileStatus = ""
	ChangedFileModified   ChangedFileStatus = "modified"
	ChangedFileUntracked  ChangedFileStatus = "untracked"
	ChangedFileAdded      ChangedFileStatus = "added"
	ChangedFileDeleted    ChangedFileStatus = "deleted"
	ChangedFileRenamed    ChangedFileStatus = "renamed"
	ChangedFileCopied     ChangedFileStatus = "copied"
	ChangedFileTypeChange ChangedFileStatus = "typechange"
)

// BranchSyncResult reports how SyncBranch handled a shared sandbox repository.
//
//grasp:enum
type BranchSyncResult string

const (
	BranchSyncUnset    BranchSyncResult = ""
	BranchSyncMissing  BranchSyncResult = "missing"
	BranchSyncCurrent  BranchSyncResult = "current"
	BranchSyncDirty    BranchSyncResult = "dirty"
	BranchSyncSwitched BranchSyncResult = "switched"
	BranchSyncAbsent   BranchSyncResult = "absent"
)
