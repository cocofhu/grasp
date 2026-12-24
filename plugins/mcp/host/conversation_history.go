package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

type ConversationHistoryRequest = message.ConversationHistoryRequest
type ConversationHistoryMessage = message.ConversationHistoryMessage
type ConversationHistoryToolResult = message.ConversationHistoryToolResult
type ConversationHistoryPage = message.ConversationHistoryPage

type ConversationHistoryProvider interface {
	ReadConversationHistory(ctx context.Context, sessionID string, req ConversationHistoryRequest) (ConversationHistoryPage, error)
}

func (h *Host) SetConversationHistoryProvider(provider ConversationHistoryProvider) {
	h.mu.Lock()
	h.conversationHistory = provider
	h.mu.Unlock()
}

func (h *Host) GetConversationHistory(ctx context.Context, call toolapi.Invocation) (string, bool) {
	sessionID, token, args := call.SessionID, call.Token, call.Arguments
	if !h.authorize(sessionID, token) {
		return "get_history failed: " + toolMessage(ErrUnauthorized), true
	}
	h.mu.RLock()
	provider := h.conversationHistory
	h.mu.RUnlock()
	if provider == nil {
		return "get_history failed: " + i18n.Text(i18n.EN, mcpmsg.HistoryUnavailable, nil), true
	}
	req, err := h.HistoryRequest(args)
	if err != nil {
		return "get_history failed: " + toolMessage(err), true
	}
	page, err := provider.ReadConversationHistory(ctx, sessionID, req)
	if err != nil {
		return "get_history failed: " + toolMessage(err), true
	}
	data, err := json.Marshal(page)
	if err != nil {
		return "get_history failed: " + toolMessage(err), true
	}
	return string(data), false
}

// HistoryRequest validates the pagination and view shared by history tools.
func (h *Host) HistoryRequest(args map[string]any) (ConversationHistoryRequest, error) {
	// Reject scope arguments rather than accidentally accepting a caller's
	// conversation ID now or after a future provider extension.
	for key := range args {
		if key != string(historyArgView) && key != string(historyArgCursor) && key != string(historyArgLimit) {
			return ConversationHistoryRequest{}, fmt.Errorf("unsupported argument %q", key)
		}
	}
	view, validView := args["view"].(string)
	cursor, validCursor := args["cursor"].(string)
	if _, ok := args["view"]; ok && (!validView || view == "") {
		return ConversationHistoryRequest{}, errors.New("view must be summary or messages")
	}
	if _, ok := args["cursor"]; ok && !validCursor {
		return ConversationHistoryRequest{}, errors.New("cursor must be a string")
	}
	req := ConversationHistoryRequest{View: message.ConversationHistoryView(view), Cursor: cursor,
		Language: i18n.EN}
	if req.View == message.ConversationHistoryViewUnset {
		req.View = message.ConversationHistoryViewSummary
	}
	if req.View != message.ConversationHistoryViewSummary && req.View != message.ConversationHistoryViewMessages {
		return ConversationHistoryRequest{}, errors.New("view must be summary or messages")
	}
	limit, ok := historyLimit(args)
	if !ok {
		return ConversationHistoryRequest{}, errors.New("limit must be between 1 and 50")
	}
	req.Limit = limit
	return req, nil
}
