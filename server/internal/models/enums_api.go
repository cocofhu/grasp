package models

// ConversationHistoryView selects the shape of a reply history response.
//
//grasp:enum
type ConversationHistoryView string

const (
	ConversationHistoryViewUnset    ConversationHistoryView = ""
	ConversationHistoryViewSummary  ConversationHistoryView = "summary"
	ConversationHistoryViewMessages ConversationHistoryView = "messages"
)

// RunListSort selects the field by which the run list is sorted.
//
//grasp:enum
type RunListSort string

const (
	RunListSortStartedAt    RunListSort = "started_at"
	RunListSortPriority     RunListSort = "priority"
	RunListSortLastActivity RunListSort = "last_activity"
)

// RunListOrder is the direction of a requested run list sort.
//
//grasp:enum
type RunListOrder string

const (
	RunListOrderAsc  RunListOrder = "asc"
	RunListOrderDesc RunListOrder = "desc"
)

// ReferenceSearchLane selects the data source of a reference search.
//
//grasp:enum
type ReferenceSearchLane string

const (
	ReferenceSearchLaneSolo       ReferenceSearchLane = "solo"
	ReferenceSearchLaneGitHub     ReferenceSearchLane = "github"
	ReferenceSearchLaneDiscussion ReferenceSearchLane = "discussion"
	ReferenceSearchLaneArtifact   ReferenceSearchLane = "artifact"
)

// WorkflowOutputKey identifies an output key with built-in presentation behavior.
//
//grasp:enum
type WorkflowOutputKey string

const (
	WorkflowOutputKeyPage    WorkflowOutputKey = "page"
	WorkflowOutputKeyContent WorkflowOutputKey = "content"
)

// AgentModelMode identifies a model source supported by an Agent coding tool.
//
//grasp:enum
type AgentModelMode string

const (
	AgentModelModePlatform   AgentModelMode = "platform"
	AgentModelModeConnection AgentModelMode = "connection"
)

// ReviewDecision identifies the decision reported by a structured review.
//
//grasp:enum
type ReviewDecision string

const (
	ReviewDecisionApprove             ReviewDecision = "approve"
	ReviewDecisionApproveWithComments ReviewDecision = "approve_with_comments"
	ReviewDecisionRequestChanges      ReviewDecision = "request_changes"
	ReviewDecisionReject              ReviewDecision = "reject"
)

// ServerProbeStatus appears in server readiness and liveness responses.
//
//grasp:enum
type ServerProbeStatus string

const (
	ServerProbeStatusReady         ServerProbeStatus = "ok"
	ServerProbeStatusAlive         ServerProbeStatus = "alive"
	ServerProbeStatusDatabaseError ServerProbeStatus = "db_error"
	ServerProbeStatusShuttingDown  ServerProbeStatus = "shutting_down"
)
