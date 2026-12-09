package httpapi

import (
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/models"

	"github.com/gin-gonic/gin"
)

// PendingPage carries the Inbox module's gate or clarify item projections.
type PendingPage struct {
	Items    []any `json:"items"`
	Total    int   `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
	HasMore  bool  `json:"hasMore"`
}

type LeftPending struct {
	Pending bool `json:"pending"`
}

// NodeContext holds the graph, artifact and execution projections shared by both panels.
type NodeContext struct {
	Nodes          []gin.H                     `json:"nodes"`
	Edges          []models.Edge               `json:"edges"`
	Artifacts      []gin.H                     `json:"artifacts"`
	NodeExecutions map[string][]map[string]any `json:"nodeExecutions"`
	NodeRuns       map[string]map[string]any   `json:"nodeRuns"`
	*ReviewSessions
}

type ReviewSessions struct {
	ReviewSessionGeneration uint64                          `json:"reviewSessionGeneration"`
	ReactSessions           gin.H                           `json:"reactSessions,omitempty"`
	DialogueByNode          map[string]engine.DialogueState `json:"dialogueByNode"`
}

type GateContext struct {
	Type models.InboxItemType `json:"type"`
	NodeContext
	Gate *Gate `json:"gate,omitempty"`
}

type Gate struct {
	RunID             string              `json:"runId"`
	NodeID            string              `json:"nodeId"`
	Iteration         int                 `json:"iteration"`
	WorkflowID        string              `json:"workflowId"`
	WorkflowName      string              `json:"workflowName"`
	Title             string              `json:"title"`
	BodyMd            string              `json:"bodyMd"`
	Actions           []models.GateAction `json:"actions"`
	Form              []models.GateField  `json:"form"`
	UpstreamNodeID    string              `json:"upstreamNodeId"`
	UpstreamIteration int                 `json:"upstreamIteration"`
	RequestedAt       time.Time           `json:"requestedAt"`
	*GateReviewSession
}

type GateReviewSession struct {
	ReactUpstreamNodeID string `json:"reactUpstreamNodeId"`
	ReactSessionAlive   bool   `json:"reactSessionAlive"`
}

type ClarifyContext struct {
	Type   models.InboxItemType `json:"type"`
	Status models.RunStatus     `json:"status"`
	NodeContext
	Clarify Clarify `json:"clarify"`
}

type Clarify struct {
	NodeID          string                `json:"nodeId"`
	Iteration       int                   `json:"iteration"`
	Turns           []models.ReactMessage `json:"turns"`
	Done            bool                  `json:"done"`
	Label           string                `json:"label"`
	PreviewArtifact string                `json:"previewArtifact,omitempty"`
	Starting        bool                  `json:"starting,omitempty"`
	FirstMessage    string                `json:"firstMessage,omitempty"`
	Takeover        bool                  `json:"takeover,omitempty"`
	Task            string                `json:"task,omitempty"`
	*ModelChoice
}

// ModelChoice includes an explicit false and empty fields when a notice is present.
type ModelChoice struct {
	ConfigurationID string `json:"currentConfigurationId"`
	ModelID         string `json:"currentModelId"`
	Set             bool   `json:"currentModelSet"`
	ReasoningEffort string `json:"reasoningEffort"`
	ServiceTier     string `json:"serviceTier"`
	Notice          string `json:"modelNotice,omitempty"`
}

func ConversationModelChoice(conv models.ReactConversation) *ModelChoice {
	notice := strings.TrimSpace(string(conv.ModelNotice))
	if !conv.CurrentModelSet && notice == "" {
		return nil
	}
	return &ModelChoice{
		ConfigurationID: conv.CurrentConfigurationID, ModelID: conv.CurrentModelID,
		Set: conv.CurrentModelSet, ReasoningEffort: conv.CurrentReasoningEffort,
		ServiceTier: conv.CurrentServiceTier, Notice: notice,
	}
}
