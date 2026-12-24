package mcp

import (
	"context"
	"encoding/json"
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
	// Reject scope arguments rather than accidentally accepting a caller's
	// conversation ID now or after a future provider extension.
	for key := range args {
		if key != string(historyArgView) && key != string(historyArgCursor) && key != string(historyArgLimit) {
			return fmt.Sprintf("get_history failed: unsupported argument %q", key), true
		}
	}
	req := ConversationHistoryRequest{View: message.ConversationHistoryView(asString(args["view"])), Cursor: asString(args["cursor"]), Limit: asInt(args["limit"]),
		Language: i18n.EN}
	if req.View == message.ConversationHistoryViewUnset {
		req.View = message.ConversationHistoryViewSummary
	}
	if req.View != message.ConversationHistoryViewSummary && req.View != message.ConversationHistoryViewMessages {
		return "get_history failed: view must be summary or messages", true
	}
	if req.Limit == 0 {
		req.Limit = 20
	}
	if req.Limit < 1 || req.Limit > 50 {
		return "get_history failed: limit must be between 1 and 50", true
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
