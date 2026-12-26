package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// runTool enforces session grants before dispatching the built-in tool.
func (h *Host) runTool(ctx context.Context, sessionID, token, name string, args map[string]any) (string, bool) {
	tool, ok := h.tools.Lookup(toolapi.ToolName(name))
	if !ok {
		return "unknown tool: " + name, true
	}
	if !h.authorize(sessionID, token) || !h.ActiveCaps(sessionID).HasTool(name) {
		return i18n.Text(i18n.EN, mcpmsg.McpToolDenied, i18n.Args{"Tool": name}), true
	}
	if err := ctx.Err(); err != nil {
		return err.Error(), true
	}
	// Grant lookup can outlive the session that presented this bearer.
	// Use the same live scope for the final check and the invocation.
	scope := h.resolveScope(sessionID)
	if scope.check(token) != "" {
		return ErrUnauthorized.Error(), true
	}
	return tool.Call(ctx, toolapi.Invocation{SessionID: sessionID, Token: token, Restricted: scope.restricted, Arguments: args})
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
