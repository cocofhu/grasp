package api

import (
	"time"

	previewtypes "github.com/cocofhu/grasp/internal/models/preview"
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
	ID        string                          `json:"id"`
	SessionID string                          `json:"sessionId"`
	Body      string                          `json:"body"`
	Selector  string                          `json:"selector,omitempty"`
	Port      int                             `json:"port,omitempty"`
	Images    []IssueImage                    `json:"images,omitempty"`
	Status    previewtypes.PreviewIssueStatus `json:"status"` // open | resolved
	CreatedAt time.Time                       `json:"createdAt"`
}

// Feedback creates, reads and deletes preview issues for a session.
type Feedback interface {
	Create(sessionID, body, selector string, port int, images []IssueImage) (Issue, error)
	ListBySession(sessionID string) []Issue
	Delete(sessionID, id string) error
}
