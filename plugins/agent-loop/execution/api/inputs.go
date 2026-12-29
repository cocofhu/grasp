package api

import (
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// CreateInput reserves an empty conversation. Sending is a separate action.
type CreateInput struct {
	// ExpectedShared is a precondition on the audience, never a grant.
	ExpectedShared         *bool                      `json:"expectedShared,omitempty"`
	ParentSessionID        string                     `json:"parentSessionId,omitempty"`
	WorkspaceMode          workspaceapi.WorkspaceMode `json:"workspaceMode,omitempty"`
	ProjectID              string                     `json:"projectId"`
	SpaceID                string                     `json:"spaceId"`
	SourceSessionID        string                     `json:"-"`
	RequestID              string                     `json:"requestId"`
	AgentName              string                     `json:"agentName"`
	Title                  string                     `json:"title"`
	InitialModelID         string                     `json:"initialModelId,omitempty"`
	InitialConfigurationID string                     `json:"initialConfigurationId,omitempty"`
	ReasoningEffort        string                     `json:"reasoningEffort,omitempty"`
	ServiceTier            string                     `json:"serviceTier,omitempty"`
}

// TurnInput carries a Conversation message and the required ID used for retries and queue events.
// Admission fingerprints original annotations to match existing receipts,
// then keeps only bounded DOM picks on new turns.
type TurnInput struct {
	// Embedded is set by the authenticated preview route, never by JSON.
	Embedded        bool                      `json:"-"`
	ClientMessageID string                    `json:"clientMessageId"`
	Text            string                    `json:"text"`
	Images          []blob.PromptImage        `json:"images,omitempty"`
	Annotations     []message.ReactAnnotation `json:"annotations,omitempty"`
	References      []chatref.ReferenceInput  `json:"references,omitempty"`
	// Steer handles the turn now instead of in queue order.
	Steer bool `json:"steer"`
}
