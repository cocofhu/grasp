package mcp

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// ReferenceReader reads context the user explicitly attached to the
// current Solo session or workflow run with @. The provider authorizes every
// read.
type ReferenceReader interface {
	ReadReference(runID, refID string, req ConversationHistoryRequest) (ConversationHistoryPage, error)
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

// ResolveArtifactReference authorizes downloading the pinned artifact revision
// through a live destination token and a reference attached to that destination.
func (h *Host) ResolveArtifactReference(runID, token, refID string) (string, int, error) {
	if !h.authorize(runID, token) {
		return "", 0, ErrUnauthorized
	}
	l := h.ActiveLanguage(runID)
	reader, ok := h.referenceReader().(interface {
		ResolveArtifactReference(l lang.Tag, runID, refID string) (string, int, error)
	})
	if !ok {
		return "", 0, errors.New(prompts.Text(l, prompts.ToolReferenceUnavailable, nil))
	}
	return reader.ResolveArtifactReference(l, runID, refID)
}

// ReferenceHintError answers a read_reference call for a reference the Agent
// reads itself (GitHub): the hint carries the commands to run instead.
type ReferenceHintError struct {
	Hint string
}

func (e *ReferenceHintError) Error() string { return e.Hint }

// referenceReader returns the configured provider when it also reads
// references; the conversation history service implements both.
func (h *Host) referenceReader() ReferenceReader {
	h.mu.RLock()
	provider := h.conversationHistory
	h.mu.RUnlock()
	reader, _ := provider.(ReferenceReader)
	return reader
}

func (h *Host) readReference(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return "read_reference failed: " + h.message(runID, ErrUnauthorized), true
	}
	reader := h.referenceReader()
	if reader == nil {
		return "read_reference failed: " + prompts.Text(h.ActiveLanguage(runID), prompts.ToolReferenceUnavailable, nil), true
	}
	for key := range args {
		if key != string(historyArgRef) && key != string(historyArgView) && key != string(historyArgCursor) && key != string(historyArgLimit) {
			return fmt.Sprintf("read_reference failed: unsupported argument %q", key), true
		}
	}
	ref := asString(args["ref"])
	if ref == "" {
		return "read_reference failed: ref is required", true
	}
	req := ConversationHistoryRequest{View: models.ConversationHistoryView(asString(args["view"])), Cursor: asString(args["cursor"]), Limit: asInt(args["limit"]),
		Language: h.ActiveLanguage(runID)}
	if req.View == models.ConversationHistoryViewUnset {
		req.View = models.ConversationHistoryViewSummary
	}
	if req.View != models.ConversationHistoryViewSummary && req.View != models.ConversationHistoryViewMessages {
		return "read_reference failed: view must be summary or messages", true
	}
	if req.Limit == 0 {
		req.Limit = 20
	}
	if req.Limit < 1 || req.Limit > 50 {
		return "read_reference failed: limit must be between 1 and 50", true
	}
	page, err := reader.ReadReference(runID, ref, req)
	if err != nil {
		var hint *ReferenceHintError
		if errors.As(err, &hint) {
			return hint.Hint, false
		}
		return "read_reference failed: " + h.message(runID, err), true
	}
	data, err := json.Marshal(page)
	if err != nil {
		return "read_reference failed: " + h.message(runID, err), true
	}
	return string(data), false
}

func referenceTool(l lang.Tag) map[string]any {
	return map[string]any{
		"name":        "read_reference",
		"description": prompts.Text(l, prompts.ToolReadReferenceDescription, nil),
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"ref"},
			"properties": map[string]any{
				"ref":    map[string]any{"type": "string", "description": prompts.Text(l, prompts.ToolReadReferenceRef, nil)},
				"view":   map[string]any{"type": "string", "enum": []string{"summary", "messages"}, "default": "summary"},
				"cursor": map[string]any{"type": "string", "description": prompts.Text(l, prompts.ToolReadReferenceCursor, nil)},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
			},
		},
	}
}
