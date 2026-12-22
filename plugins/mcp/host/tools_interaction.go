package mcp

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// toolAskQuestion records choice questions for the human.
func (h *Host) ToolAskQuestion(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "ask_question failed: " + h.message(sessionID, ErrUnauthorized), true
	}
	if !toolAllowed(h.ActiveCaps(sessionID), models.ToolAskQuestion) {
		return h.text(sessionID, prompts.McpAskQuestionUnavailable, nil), true
	}
	qs := parseQuestions(args["questions"])
	if len(qs) == 0 {
		return h.text(sessionID, prompts.McpAskQuestionInvalid, nil), true
	}
	h.SetPendingQuestions(sessionID, qs)
	return h.text(sessionID, prompts.McpAskQuestionOk, prompts.Args{"Count": len(qs)}), false
}

// toolAskForm records a form for the human to fill.
func (h *Host) ToolAskForm(sessionID, token string, args map[string]any) (string, bool) {
	if !h.authorize(sessionID, token) {
		return "ask_form failed: " + h.message(sessionID, ErrUnauthorized), true
	}
	if !toolAllowed(h.ActiveCaps(sessionID), models.ToolAskForm) {
		return h.toolDeniedMsg(sessionID, "ask_form"), true
	}
	forms := parseForms(args)
	if len(forms) == 0 {
		return h.text(sessionID, prompts.McpAskFormInvalid, nil), true
	}
	h.SetPendingForms(sessionID, forms)
	nFields := 0
	for _, f := range forms {
		nFields += len(f.Fields)
	}
	return h.text(sessionID, prompts.McpAskFormOk, prompts.Args{"Fields": nFields}), false
}
