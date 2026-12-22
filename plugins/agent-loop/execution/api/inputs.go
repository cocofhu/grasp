package api

import (
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/models"
)

// CreateInput reserves an empty conversation. Sending is a separate action.
type CreateInput struct {
	WorkspaceMode          models.WorkspaceMode `json:"workspaceMode,omitempty"`
	ProjectID              string               `json:"projectId"`
	SpaceID                string               `json:"spaceId"`
	SourceSessionID        string               `json:"-"`
	RequestID              string               `json:"requestId"`
	AgentName              string               `json:"agentName"`
	Title                  string               `json:"title"`
	InitialModelID         string               `json:"initialModelId,omitempty"`
	InitialConfigurationID string               `json:"initialConfigurationId,omitempty"`
	ReasoningEffort        string               `json:"reasoningEffort,omitempty"`
	ServiceTier            string               `json:"serviceTier,omitempty"`
}

// TurnInput carries a Conversation message and the required ID used for retries and queue events.
type TurnInput struct {
	ClientMessageID string                            `json:"clientMessageId"`
	Text            string                            `json:"text"`
	Images          []conversationwire.Image          `json:"images,omitempty"`
	Annotations     []conversationwire.Annotation     `json:"annotations,omitempty"`
	References      []conversationwire.ReferenceInput `json:"references,omitempty"`
	// Steer handles the turn now instead of in queue order.
	Steer bool `json:"steer"`
}
