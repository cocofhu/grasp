package session

import "github.com/cocofhu/grasp/internal/conversationwire"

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
	ConversationEventArtifact         ConversationEvent = "artifact"
	ConversationEventWorkspaceChanged ConversationEvent = "workspace_changed"
)

const referenceHintNoRepo = conversationwire.NoRepository

const (
	// ConversationListFilter selects which Conversation statuses to list.
	ConversationListFilterUnset  = ""
	ConversationListFilterActive = "active"
)
