package mcp

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// toolAskQuestion records choice questions for the human.
func (h *Host) toolAskQuestion(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return "ask_question failed: " + h.message(runID, ErrUnauthorized), true
	}
	// Granted Agents, plus any Agent parked in its post-run review: an
	// autonomous run has no human watching, so it must not stall on a
	// choice that will never be surfaced.
	if !toolAllowed(h.ActiveCaps(runID), models.ToolAskQuestion) && !h.reviewAgentInReview(runID) {
		return h.text(runID, prompts.McpAskQuestionUnavailable, nil), true
	}
	qs := parseQuestions(args["questions"])
	if len(qs) == 0 {
		return h.text(runID, prompts.McpAskQuestionInvalid, nil), true
	}
	h.SetPendingQuestions(runID, h.ActiveNode(runID), qs)
	return h.text(runID, prompts.McpAskQuestionOk, prompts.Args{"Count": len(qs)}), false
}

// toolAskForm records a form for the human to fill.
func (h *Host) toolAskForm(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return "ask_form failed: " + h.message(runID, ErrUnauthorized), true
	}
	if !toolAllowed(h.ActiveCaps(runID), models.ToolAskForm) {
		return h.toolDeniedMsg(runID, "ask_form"), true
	}
	forms := parseForms(args)
	if len(forms) == 0 {
		return h.text(runID, prompts.McpAskFormInvalid, nil), true
	}
	h.SetPendingForms(runID, h.ActiveNode(runID), forms)
	nFields := 0
	for _, f := range forms {
		nFields += len(f.Fields)
	}
	return h.text(runID, prompts.McpAskFormOk, prompts.Args{"Fields": nFields}), false
}
