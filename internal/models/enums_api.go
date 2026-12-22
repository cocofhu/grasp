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

// ReferenceSearchLane selects the data source of a reference search.
//
//grasp:enum
type ReferenceSearchLane string

const (
	ReferenceSearchLaneConversation ReferenceSearchLane = "conversation"
	ReferenceSearchLaneGitHub       ReferenceSearchLane = "github"
	ReferenceSearchLaneDiscussion   ReferenceSearchLane = "discussion"
	ReferenceSearchLaneArtifact     ReferenceSearchLane = "artifact"
)

// AgentModelMode identifies a model source supported by an Agent coding tool.
//
//grasp:enum
type AgentModelMode string

const (
	AgentModelModePlatform   AgentModelMode = "platform"
	AgentModelModeConnection AgentModelMode = "connection"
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
