package mcp

import (
	"context"

	toolapi "github.com/cocofhu/grasp/internal/mcp/toolreg/api"
)

type ProposalTool func(context.Context, string, string, string, map[string]any) (string, error)

// SetProposalTool registers the authenticated proposal writer at startup.
// The MCP surface intentionally has no endpoint for approval or sending.
func (h *Host) SetProposalTool(propose ProposalTool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.propose = propose
}

func (h *Host) proposalHandler(name string) toolapi.Handler {
	return func(ctx context.Context, call toolapi.Invocation) (string, bool) {
		h.mu.RLock()
		propose := h.propose
		h.mu.RUnlock()
		if propose == nil || !h.authorize(call.RunID, call.Token) || !h.nodeToolAllowed(call.RunID, name) {
			return h.toolDeniedMsg(call.RunID, name), true
		}
		result, err := propose(ctx, call.RunID, call.Token, name, call.Arguments)
		if err != nil {
			return err.Error(), true
		}
		return result, false
	}
}
