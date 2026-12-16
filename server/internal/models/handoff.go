package models

import (
	"github.com/cocofhu/grasp/internal/lang"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
)

// Handoff is what an Agent node tells the node after it. The agent writes it
// with node_complete (required whenever the node has a downstream, on success
// and on failure); when the agent never gets there the platform writes one
// from the failure. Stored on the node's outputs and shown on the run canvas.
const (
	OutputHandoff       = "handoff"
	OutputHandoffSource = "handoff_source"

	HandoffMaxRunes = workflowgraph.HandoffMaxRunes
)

// VisitHandoff also reads the interim session executor's output key.
func VisitHandoff(outputs map[string]any) string {
	text, _ := outputs[OutputHandoff].(string)
	if text == "" {
		text, _ = outputs["outcome_handoff"].(string)
	}
	return text
}

type HandoffTarget = workflowgraph.HandoffTarget

// UpstreamHandoff is the handoff a node receives from the node that routed to it.
type UpstreamHandoff struct {
	NodeID string
	Label  string
	Text   string
	Source HandoffSource
	Status NodeRunStatus // the upstream node's status: completed | failed
}

type HandoffTargets = workflowgraph.HandoffTargets

func HandoffTargetsText(l lang.Tag, targets []HandoffTarget) string {
	return workflowgraph.HandoffTargetsText(l, targets)
}
