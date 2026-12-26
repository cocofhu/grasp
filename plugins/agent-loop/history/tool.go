package history

import (
	"context"
	"encoding/json"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	mcpapi "github.com/cocofhu/grasp/plugins/mcp/api"
)

// GetHistory binds the installed transcript reader to the authorized invocation.
func GetHistory(check func(sessionID, token string) error,
	read func(context.Context, string, mcpapi.HistoryRequest) (message.ConversationHistoryPage, error)) toolapi.Handler {
	return func(ctx context.Context, call toolapi.Invocation) (string, bool) {
		const failure = "get_history failed: "
		if err := check(call.SessionID, call.Token); err != nil {
			return failure + i18n.Message(i18n.EN, err), true
		}
		var req mcpapi.HistoryRequest
		if err := req.ParseToolArguments(call.Arguments); err != nil {
			return failure + i18n.Message(i18n.EN, err), true
		}
		page, err := read(ctx, call.SessionID, req)
		if err != nil {
			return failure + i18n.Message(i18n.EN, err), true
		}
		data, err := json.Marshal(page)
		if err != nil {
			return failure + i18n.Message(i18n.EN, err), true
		}
		return string(data), false
	}
}
