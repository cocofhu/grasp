package session

import "github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"

// ConversationPhase tracks a live Conversation turn's progress.
//
//grasp:enum
type ConversationPhase string

const (
	ConversationPhasePreparing ConversationPhase = "preparing"
	ConversationPhaseRunning   ConversationPhase = "running"
	ConversationPhaseIdle      ConversationPhase = ""
)

// ConversationEvent identifies Conversation-specific stream messages.
//
//grasp:enum
type ConversationEvent string

const (
	ConversationEventStatus           ConversationEvent = "status"
	ConversationEventPhase            ConversationEvent = "phase"
	ConversationEventModel            ConversationEvent = "model"
	ConversationEventExecution        ConversationEvent = "execution"
	ConversationEventWorkspaceChanged ConversationEvent = "workspace_changed"
)

const referenceHintNoRepo = gitref.NoRepository

const (
	// ConversationListFilter selects which Conversation statuses to list.
	ConversationListFilterUnset  = ""
	ConversationListFilterActive = "active"
)
