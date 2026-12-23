package mcp

import (
	"context"
	"strings"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

type WorkspaceTool func(context.Context, string, string, string, map[string]any) (string, error)

// SetWorkspaceTool registers the authenticated workspace and handoff executor.
func (h *Host) SetWorkspaceTool(workspaceTool WorkspaceTool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.workspaceTool = workspaceTool
}

func (h *Host) WorkspaceHandler(name string) toolapi.Handler {
	return func(ctx context.Context, call toolapi.Invocation) (string, bool) {
		h.mu.RLock()
		workspaceTool := h.workspaceTool
		h.mu.RUnlock()
		if workspaceTool == nil || !h.authorize(call.SessionID, call.Token) || !h.sessionToolAllowed(call.SessionID, name) {
			return h.toolDeniedMsg(call.SessionID, name), true
		}
		if name == string(grantsapi.WorkspaceToolHandoff) {
			// Match the decoder's case-insensitive struct field handling.
			for key, value := range call.Arguments {
				if value != nil && strings.EqualFold(key, "workspace") && !h.sessionToolAllowed(call.SessionID, string(grantsapi.WorkspaceToolCreate)) {
					return h.toolDeniedMsg(call.SessionID, string(grantsapi.WorkspaceToolCreate)), true
				}
			}
		}
		result, err := workspaceTool(ctx, call.SessionID, call.Token, name, call.Arguments)
		if err != nil {
			return err.Error(), true
		}
		return result, false
	}
}
