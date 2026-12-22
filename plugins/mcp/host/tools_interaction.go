package mcp

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// toolAskQuestion records choice questions for the human.
func (h *Host) ToolAskQuestion(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "ask_question failed: " + toolMessage(ErrUnauthorized), true
	}
	if !toolAllowed(h.ActiveCaps(sessionID), models.ToolAskQuestion) {
		return toolPrompt(prompts.McpAskQuestionUnavailable, nil), true
	}
	qs := parseQuestions(args["questions"])
	if len(qs) == 0 {
		return toolPrompt(prompts.McpAskQuestionInvalid, nil), true
	}
	if h.StoreInteraction == nil {
		return "ask_question failed: conversation unavailable", true
	}
	if err := h.StoreInteraction(sessionID, qs, nil); err != nil {
		return "ask_question failed: " + err.Error(), true
	}
	return toolPrompt(prompts.McpAskQuestionOk, prompts.Args{"Count": len(qs)}), false
}

// toolAskForm records a form for the human to fill.
func (h *Host) ToolAskForm(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "ask_form failed: " + toolMessage(ErrUnauthorized), true
	}
	if !toolAllowed(h.ActiveCaps(sessionID), models.ToolAskForm) {
		return h.toolDeniedMsg(sessionID, "ask_form"), true
	}
	forms := parseForms(args)
	if len(forms) == 0 {
		return toolPrompt(prompts.McpAskFormInvalid, nil), true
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
	return toolPrompt(prompts.McpAskFormOk, prompts.Args{"Fields": nFields}), false
}
