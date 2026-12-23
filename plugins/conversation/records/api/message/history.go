package message

import (
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// ConversationHistoryRequest pages backward through one fixed history snapshot.
// Cursor is opaque and is always checked against the token's current session.
type ConversationHistoryRequest struct {
	View   ConversationHistoryView `json:"view"`
	Cursor string                  `json:"cursor,omitempty"`
	Limit  int                     `json:"limit,omitempty"`
	// The internal renderer uses English for MCP output. Callers cannot override it.
	Language lang.Tag `json:"-"`
}

// ConversationHistoryMessage deliberately excludes raw ACP events and inline
// attachment bytes. Tool and file activity remains in the original transcript.
type ConversationHistoryMessage struct {
	Files       []attachments.ArtifactAttachment `json:"files,omitempty"`
	ID          string                           `json:"id"`
	Role        string                           `json:"role"`
	Content     string                           `json:"content"`
	Status      string                           `json:"status,omitempty"`
	Error       string                           `json:"error,omitempty"`
	Images      []blob.PromptImage               `json:"attachments,omitempty"`
	CreatedAt   time.Time                        `json:"createdAt"`
	ToolResults []ConversationHistoryToolResult  `json:"tool_results,omitempty"`
	// Steers are user messages this reply's turn took mid-flight; they have no
	// message of their own.
	Steers     []string    `json:"steers,omitempty"`
	SteerItems []SteerItem `json:"steer_items,omitempty"`
}

type ConversationHistoryToolResult struct {
	ID     string `json:"id"`
	Title  string `json:"title,omitempty"`
	Status string `json:"status,omitempty"`
	Text   string `json:"text,omitempty"`
}

type ConversationHistoryPage struct {
	ConversationID string                       `json:"conversationId"`
	Ref            string                       `json:"ref,omitempty"`
	HistoryVersion string                       `json:"history_version"`
	Summary        string                       `json:"summary,omitempty"`
	Artifact       *ReferenceArtifact           `json:"artifact,omitempty"`
	Messages       []ConversationHistoryMessage `json:"messages"`
	NextCursor     string                       `json:"next_cursor,omitempty"`
	HasMore        bool                         `json:"has_more"`
}

type ReferenceArtifact struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	MIMEType  string `json:"mimeType"`
	Revision  int    `json:"revision"`
	Content   string `json:"content,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Download  string `json:"download"`
}
