package mcp

import (
	"github.com/cocofhu/grasp/internal/prompts"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// toolAskQuestion records choice questions for the human.
func (h *Host) ToolAskQuestion(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "ask_question failed: " + toolMessage(ErrUnauthorized), true
	}
	if !toolAllowed(h.ActiveCaps(sessionID), grantsapi.ToolAskQuestion) {
		return toolPrompt(mcpmsg.McpAskQuestionUnavailable, nil), true
	}
	qs := parseQuestions(args["questions"])
	if len(qs) == 0 {
		return toolPrompt(mcpmsg.McpAskQuestionInvalid, nil), true
	}
	if h.StoreInteraction == nil {
		return "ask_question failed: conversation unavailable", true
	}
	if err := h.StoreInteraction(sessionID, qs, nil); err != nil {
		return "ask_question failed: " + err.Error(), true
	}
	return toolPrompt(mcpmsg.McpAskQuestionOk, prompts.Args{"Count": len(qs)}), false
}

// toolAskForm records a form for the human to fill.
func (h *Host) ToolAskForm(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "ask_form failed: " + toolMessage(ErrUnauthorized), true
	}
	if !toolAllowed(h.ActiveCaps(sessionID), grantsapi.ToolAskForm) {
		return h.toolDeniedMsg(sessionID, "ask_form"), true
	}
	forms := parseForms(args)
	if len(forms) == 0 {
		return toolPrompt(mcpmsg.McpAskFormInvalid, nil), true
	}
	if h.StoreInteraction == nil {
		return "ask_form failed: conversation unavailable", true
	}
	if err := h.StoreInteraction(sessionID, nil, forms); err != nil {
		return "ask_form failed: " + err.Error(), true
	}
	nFields := 0
	for _, f := range forms {
		nFields += len(f.Fields)
	}
	return toolPrompt(mcpmsg.McpAskFormOk, prompts.Args{"Fields": nFields}), false
}
