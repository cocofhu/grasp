package models

// GateActionKeyword identifies a reserved action understood by shared gate workflows.
//
//grasp:enum
type GateActionKeyword string

const (
	GateActionKeywordApprove GateActionKeyword = "approve"
	GateActionKeywordConfirm GateActionKeyword = "confirm"
	GateActionKeywordReject  GateActionKeyword = "reject"
	GateActionKeywordPass    GateActionKeyword = "pass"
	GateActionKeywordFail    GateActionKeyword = "fail"
	GateActionKeywordRevise  GateActionKeyword = "revise"
)

// ConversationHistoryView selects the shape of a reply history response.
//
//grasp:enum
type ConversationHistoryView string

const (
	ConversationHistoryViewUnset    ConversationHistoryView = ""
	ConversationHistoryViewSummary  ConversationHistoryView = "summary"
	ConversationHistoryViewMessages ConversationHistoryView = "messages"
)

// InboxItemType identifies the inbox entry family.
//
//grasp:enum
type InboxItemType string

const (
	InboxItemTypeGate    InboxItemType = "gate"
	InboxItemTypeClarify InboxItemType = "clarify"
)

// ConversationKind distinguishes a clarify session from a post-run review session.
//
//grasp:enum
type ConversationKind string

const (
	ConversationKindUnset   ConversationKind = ""
	ConversationKindClarify ConversationKind = "clarify"
	ConversationKindReview  ConversationKind = "review"
)

// InboxConversationState marks an inbox conversation starting or processing a reply.
//
//grasp:enum
type InboxConversationState string

const (
	InboxConversationStateUnset    InboxConversationState = ""
	InboxConversationStateStarting InboxConversationState = "starting"
	InboxConversationStateReplying InboxConversationState = "replying"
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

// ReviewTurnSource routes an incoming conversation turn to a node or gate.
//
//grasp:enum
type ReviewTurnSource string

const (
	ReviewTurnSourceNode ReviewTurnSource = "node"
	ReviewTurnSourceGate ReviewTurnSource = "gate"
)

// PublicRunFrameKind identifies run stream frames consumed by public share viewers.
//
//grasp:enum
type PublicRunFrameKind string

const (
	PublicRunFrameKindDialogue PublicRunFrameKind = "dialogue"
	PublicRunFrameKindVisitor  PublicRunFrameKind = "visitor"
	PublicRunFrameKindReview   PublicRunFrameKind = "review"
	PublicRunFrameKindACP      PublicRunFrameKind = "acp"
	PublicRunFrameKindLive     PublicRunFrameKind = "live"
)

// WorkflowOutputKey identifies an output key with built-in presentation behavior.
//
//grasp:enum
type WorkflowOutputKey string

const (
	WorkflowOutputKeyPage    WorkflowOutputKey = "page"
	WorkflowOutputKeyContent WorkflowOutputKey = "content"
)

// ExternalResumeStatus records the result of an action performed through a share link.
//
//grasp:enum
type ExternalResumeStatus string

const (
	ExternalResumeStatusUnset            ExternalResumeStatus = ""
	ExternalResumeStatusNone             ExternalResumeStatus = "none"
	ExternalResumeStatusApproved         ExternalResumeStatus = "approved"
	ExternalResumeStatusRejected         ExternalResumeStatus = "rejected"
	ExternalResumeStatusExpired          ExternalResumeStatus = "expired"
	ExternalResumeStatusRevoked          ExternalResumeStatus = "revoked"
	ExternalResumeStatusUsed             ExternalResumeStatus = "used"
	ExternalResumeStatusBusy             ExternalResumeStatus = "busy"
	ExternalResumeStatusConfirmed        ExternalResumeStatus = "confirmed"
	ExternalResumeStatusSandboxBusy      ExternalResumeStatus = "sandbox_busy"
	ExternalResumeStatusValidationFailed ExternalResumeStatus = "validation_failed"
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
