package mcp

import (
	"encoding/json"
	"fmt"

	"github.com/cocofhu/grasp/internal/lang"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

type ConversationHistoryRequest = conversationwire.ConversationHistoryRequest
type ConversationHistoryMessage = conversationwire.ConversationHistoryMessage
type ConversationHistoryToolResult = conversationwire.ConversationHistoryToolResult
type ConversationHistoryPage = conversationwire.ConversationHistoryPage

type ConversationHistoryProvider interface {
	ReadConversationHistory(sessionID string, req ConversationHistoryRequest) (ConversationHistoryPage, error)
}

func (h *Host) SetConversationHistoryProvider(provider ConversationHistoryProvider) {
	h.mu.Lock()
	h.conversationHistory = provider
	h.mu.Unlock()
}

func (h *Host) GetConversationHistory(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "get_history failed: " + h.message(sessionID, ErrUnauthorized), true
	}
	h.mu.RLock()
	provider := h.conversationHistory
	h.mu.RUnlock()
	if provider == nil {
		return "get_history failed: " + prompts.Text(lang.EN, prompts.HistoryUnavailable, nil), true
	}
	// Reject scope arguments rather than accidentally accepting a caller's
	// conversation ID now or after a future provider extension.
	for key := range args {
		if key != string(historyArgView) && key != string(historyArgCursor) && key != string(historyArgLimit) {
			return fmt.Sprintf("get_history failed: unsupported argument %q", key), true
		}
	}
	req := ConversationHistoryRequest{View: models.ConversationHistoryView(asString(args["view"])), Cursor: asString(args["cursor"]), Limit: asInt(args["limit"]),
		Language: lang.EN}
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
	page, err := provider.ReadConversationHistory(sessionID, req)
	if err != nil {
		return "get_history failed: " + h.message(sessionID, err), true
	}
	data, err := json.Marshal(page)
	if err != nil {
		return "get_history failed: " + h.message(sessionID, err), true
	}
	return string(data), false
}
