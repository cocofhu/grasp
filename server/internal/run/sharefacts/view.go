// Package sharefacts describes the run state needed by share links.
package sharefacts

import "github.com/cocofhu/grasp/internal/models"

// Node, GateAction and GateField are the frozen graph node and decision values.
type Node = models.Node
type GateAction = models.GateAction
type GateField = models.GateField

// Run is the run snapshot used to resolve a share link.
type Run struct {
	ID     string           `json:"id"`
	Status models.RunStatus `json:"status"`
	Graph  models.Graph     `json:"-"`
}

// Gate describes the decision bound to a human gate share link.
type Gate struct {
	ID             uint                `json:"-"`
	RunID          string              `json:"runId"`
	NodeID         string              `json:"nodeId"`
	Iteration      int                 `json:"iteration"`
	Title          string              `json:"title"`
	BodyMd         string              `json:"bodyMd"`
	Actions        []models.GateAction `json:"actions"`
	Form           []models.GateField  `json:"form"`
	UpstreamNodeID string              `json:"upstreamNodeId,omitempty"`
	Resolved       bool                `json:"resolved"`
}

// Conversation identifies the review or clarify visit and whether it ended.
type Conversation struct {
	ID        uint `json:"-"`
	Iteration int  `json:"iteration"`
	Done      bool `json:"done"`
}

// IsShareableReviewSession reports whether a node can share its human conversation.
func IsShareableReviewSession(node *models.Node) bool {
	return node != nil && node.Caps.Interactive()
}
