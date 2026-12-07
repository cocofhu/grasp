package mcp

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// ConversationHistoryRequest pages backward through one fixed history snapshot.
// Cursor is opaque and is always checked against the token's current session.
type ConversationHistoryRequest struct {
	View   models.ConversationHistoryView `json:"view"`
	Cursor string                         `json:"cursor,omitempty"`
	Limit  int                            `json:"limit,omitempty"`
	// Language is the reading Agent's language, set by the host.
	Language lang.Tag `json:"-"`
}

// ConversationHistoryMessage deliberately excludes raw ACP events and inline
// attachment bytes. Tool and file activity remains in the original transcript.
type ConversationHistoryMessage struct {
	Files       []models.ArtifactAttachment     `json:"files,omitempty"`
	ID          string                          `json:"id"`
	Role        string                          `json:"role"`
	Content     string                          `json:"content"`
	Status      string                          `json:"status,omitempty"`
	Error       string                          `json:"error,omitempty"`
	Images      []models.PromptImage            `json:"attachments,omitempty"`
	CreatedAt   time.Time                       `json:"createdAt"`
	ToolResults []ConversationHistoryToolResult `json:"tool_results,omitempty"`
	// Steers are user messages this reply's turn took mid-flight; they have no
	// message of their own.
	Steers []string `json:"steers,omitempty"`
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

type ConversationHistoryProvider interface {
	ReadConversationHistory(runID string, req ConversationHistoryRequest) (ConversationHistoryPage, error)
}

func (h *Host) SetConversationHistoryProvider(provider ConversationHistoryProvider) {
	h.mu.Lock()
	h.conversationHistory = provider
	h.mu.Unlock()
}

func (h *Host) getConversationHistory(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return "get_history failed: " + h.message(runID, ErrUnauthorized), true
	}
	h.mu.RLock()
	provider := h.conversationHistory
	h.mu.RUnlock()
	if provider == nil {
		return "get_history failed: " + prompts.Text(h.ActiveLanguage(runID), prompts.HistoryUnavailable, nil), true
	}
	// Reject scope arguments rather than accidentally accepting a caller's
	// conversation ID now or after a future provider extension.
	for key := range args {
		if key != string(historyArgView) && key != string(historyArgCursor) && key != string(historyArgLimit) {
			return fmt.Sprintf("get_history failed: unsupported argument %q", key), true
		}
	}
	req := ConversationHistoryRequest{View: models.ConversationHistoryView(asString(args["view"])), Cursor: asString(args["cursor"]), Limit: asInt(args["limit"]),
		Language: h.ActiveLanguage(runID)}
	if req.View == models.ConversationHistoryViewUnset {
		req.View = models.ConversationHistoryViewSummary
	}
	if req.View != models.ConversationHistoryViewSummary && req.View != models.ConversationHistoryViewMessages {
		return "get_history failed: view must be summary or messages", true
	}
	if req.Limit == 0 {
		req.Limit = 20
	}
	if req.Limit < 1 || req.Limit > 50 {
		return "get_history failed: limit must be between 1 and 50", true
	}
	page, err := provider.ReadConversationHistory(runID, req)
	if err != nil {
		return "get_history failed: " + h.message(runID, err), true
	}
	data, err := json.Marshal(page)
	if err != nil {
		return "get_history failed: " + h.message(runID, err), true
	}
	return string(data), false
}

func conversationHistoryTool(l lang.Tag) map[string]any {
	return map[string]any{
		"name":        "get_history",
		"description": prompts.Text(l, prompts.ToolGetHistoryDescription, nil),
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"view":   map[string]any{"type": "string", "enum": []string{"summary", "messages"}, "default": "summary"},
				"cursor": map[string]any{"type": "string", "description": prompts.Text(l, prompts.ToolGetHistoryCursor, nil)},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
			},
		},
	}
}
