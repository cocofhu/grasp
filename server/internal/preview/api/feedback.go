package api

import (
	"time"

	previewtypes "github.com/cocofhu/grasp/internal/preview/types"
)

// IssueImage is an inline or stored attachment on preview feedback.
type IssueImage struct {
	Data      string `json:"data,omitempty"`      // base64 (no data: prefix); cleared before DB write
	Ref       string `json:"ref,omitempty"`       // blob:{id} after externalization
	MimeType  string `json:"mimeType"`            // e.g. image/png or application/pdf
	Name      string `json:"name,omitempty"`      // original filename when known
	SizeBytes int64  `json:"sizeBytes,omitempty"` // decoded byte length when known
	// History is wire-only: an earlier turn's attachment re-sent so the
	// sandbox has it on disk again. Never set on persisted rows.
	History bool `json:"history,omitempty"`
}

// Issue is a human-reported preview problem shown in the UI and review flow.
type Issue struct {
	ID           string                          `json:"id"`
	RunID        string                          `json:"runId"`
	NodeID       string                          `json:"nodeId"`
	WorkflowID   string                          `json:"workflowId"`
	WorkflowName string                          `json:"workflowName"`
	Body         string                          `json:"body"`
	Selector     string                          `json:"selector,omitempty"`
	Port         int                             `json:"port,omitempty"`
	Images       []IssueImage                    `json:"images,omitempty"`
	Status       previewtypes.PreviewIssueStatus `json:"status"` // open | resolved
	CreatedAt    time.Time                       `json:"createdAt"`
}

// Feedback creates, reads and deletes preview issues for a run node.
type Feedback interface {
	Create(runID, nodeID, body, selector string, port int, images []IssueImage) (Issue, error)
	ListByRunNode(runID, nodeID string) []Issue
	Delete(runID, nodeID, id string) error
}

// GateFeedback reads unresolved reports and records their review outcome.
type GateFeedback interface {
	OpenByRunNode(runID, nodeID string) ([]Issue, error)
	MarkResolvedByNode(runID, nodeID string) error
}
