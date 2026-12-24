package mcp

import (
	"context"

	"github.com/cocofhu/grasp/kernel/i18n"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// ToolAskQuestion records choice questions for the human.
func (h *Host) ToolAskQuestion(ctx context.Context, call toolapi.Invocation, qs []message.ReactQuestion) (string, bool) {
	sessionID, token := call.SessionID, call.Token
	if !h.authorize(sessionID, token) {
		return "ask_question failed: " + toolMessage(ErrUnauthorized), true
	}
	if !toolAllowed(h.ActiveCaps(sessionID), grantsapi.ToolAskQuestion) {
		return toolPrompt(mcpmsg.McpAskQuestionUnavailable, nil), true
	}
	if len(qs) == 0 {
		return toolPrompt(mcpmsg.McpAskQuestionInvalid, nil), true
	}
	if h.StoreInteraction == nil {
		return "ask_question failed: conversation unavailable", true
	}
	if err := h.StoreInteraction(ctx, sessionID, qs, nil); err != nil {
		return "ask_question failed: " + err.Error(), true
	}
	return toolPrompt(mcpmsg.McpAskQuestionOk, i18n.Args{"Count": len(qs)}), false
}

// ToolAskForm records a form for the human to fill.
func (h *Host) ToolAskForm(ctx context.Context, call toolapi.Invocation, forms []message.ReactForm) (string, bool) {
	sessionID, token := call.SessionID, call.Token
	if !h.authorize(sessionID, token) {
		return "ask_form failed: " + toolMessage(ErrUnauthorized), true
	}
	if !toolAllowed(h.ActiveCaps(sessionID), grantsapi.ToolAskForm) {
		return h.toolDeniedMsg(sessionID, "ask_form"), true
	}
	if len(forms) == 0 {
		return toolPrompt(mcpmsg.McpAskFormInvalid, nil), true
	}
	if h.StoreInteraction == nil {
		return "ask_form failed: conversation unavailable", true
	}
	if err := h.StoreInteraction(ctx, sessionID, nil, forms); err != nil {
		return "ask_form failed: " + err.Error(), true
	}
	nFields := 0
	for _, f := range forms {
		nFields += len(f.Fields)
	}
	return toolPrompt(mcpmsg.McpAskFormOk, i18n.Args{"Fields": nFields}), false
}
