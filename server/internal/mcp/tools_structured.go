package mcp

import (
	"encoding/json"

	"github.com/cocofhu/grasp/internal/mcp/structured"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// toolSetClarifiedRequirement writes clarified_requirement.json; non-bug work drops a leftover root_cause.json.
func (h *Host) toolSetClarifiedRequirement(runID, token string, args map[string]any) (string, bool) {
	doc, err := structured.ParseClarifiedRequirement(args)
	tracksRootCause := h.ActiveCaps(runID).WritesSchema(models.SchemaRootCause)
	if err == nil && tracksRootCause && doc.WorkKind == structured.WorkKindUnset {
		err = prompts.NewError(prompts.McpWorkKindRequired, nil)
	}
	msg, isErr := h.structuredSet(runID, token, "set_clarified_requirement", structured.ClarifiedRequirementArtifactName, doc, err,
		h.text(runID, prompts.McpClarifiedRequirementOk, prompts.Args{"Goals": len(doc.Goals), "Requirements": len(doc.FunctionalRequirements)}))
	if !isErr && tracksRootCause && doc.WorkKind != structured.WorkKindUnset && doc.WorkKind != structured.WorkKindBug {
		// Non-bug work must not keep a leftover root_cause.json.
		h.deleteArtifactIfPresent(runID, token, structured.RootCauseArtifactName)
	}
	return msg, isErr
}

// toolSetResearch writes research.json.
func (h *Host) toolSetResearch(runID, token string, args map[string]any) (string, bool) {
	doc, err := structured.ParseResearch(args)
	return h.structuredSet(runID, token, "set_research", structured.ResearchArtifactName, doc, err,
		h.text(runID, prompts.McpResearchOk, prompts.Args{"Questions": len(doc.Questions), "Findings": len(doc.Findings)}))
}

// toolSetRootCause writes root_cause.json unless the clarified work kind is not a bug.
func (h *Host) toolSetRootCause(runID, token string, args map[string]any) (string, bool) {
	doc, err := structured.ParseRootCause(args)
	if err == nil {
		if cr, rerr := h.ReadArtifact(runID, token, structured.ClarifiedRequirementArtifactName); rerr == nil {
			if wk := structured.ClarifiedWorkKind(cr); wk != structured.WorkKindUnset && wk != structured.WorkKindBug {
				err = prompts.NewError(prompts.McpRootCauseNotBug, prompts.Args{"WorkKind": wk})
			}
		}
	}
	return h.structuredSet(runID, token, "set_root_cause", structured.RootCauseArtifactName, doc, err,
		h.text(runID, prompts.McpRootCauseOk, prompts.Args{"Evidence": len(doc.Evidence), "Diagrams": len(doc.Diagrams)}))
}

// toolSetTestResult writes test_result.json after checking its screenshot artifacts exist.
func (h *Host) toolSetTestResult(runID, token string, args map[string]any) (string, bool) {
	doc, err := structured.ParseTestResult(args)
	if err == nil {
		// Validate refs then store artifact-only screenshots.
		if valErr := doc.ValidateScreenshotArtifacts(func(name string) bool {
			_, rerr := h.ReadArtifact(runID, token, name)
			return rerr == nil
		}); valErr != nil {
			return "set_test_result failed: " + h.message(runID, valErr), true
		}
	}
	return h.structuredSet(runID, token, "set_test_result", structured.TestResultArtifactName, doc, err,
		h.text(runID, prompts.McpTestResultOk, prompts.Args{"Passed": doc.Passed, "Failed": doc.Failed, "Skipped": doc.Skipped}))
}

// toolSetReview writes review.json.
func (h *Host) toolSetReview(runID, token string, args map[string]any) (string, bool) {
	doc, err := structured.ParseReview(args)
	return h.structuredSet(runID, token, "set_review", structured.ReviewArtifactName, doc, err,
		h.text(runID, prompts.McpReviewOk, prompts.Args{"Verdict": doc.Verdict, "Findings": len(doc.Findings)}))
}

// toolSetImplementationResult writes implementation_result.json.
func (h *Host) toolSetImplementationResult(runID, token string, args map[string]any) (string, bool) {
	doc, err := structured.ParseImplementationResult(args)
	return h.structuredSet(runID, token, "set_implementation_result", structured.ImplementationResultArtifactName, doc, err,
		h.text(runID, prompts.McpImplementationResultOk, nil))
}

// toolSetMergeRequest writes merge_request.json.
func (h *Host) toolSetMergeRequest(runID, token string, args map[string]any) (string, bool) {
	doc, err := structured.ParseMergeRequest(args)
	return h.structuredSet(runID, token, "set_merge_request", structured.MergeRequestArtifactName, doc, err,
		h.text(runID, prompts.McpMergeRequestOk, prompts.Args{"Repos": len(doc.Items)}))
}

// toolSetPreflight writes preflight.json.
func (h *Host) toolSetPreflight(runID, token string, args map[string]any) (string, bool) {
	doc, err := structured.ParsePreflight(args)
	return h.structuredSet(runID, token, "set_preflight", structured.PreflightArtifactName, doc, err,
		h.text(runID, prompts.McpPreflightOk, prompts.Args{"Fields": len(doc.Fields)}))
}

// structuredSet is the shared handler for every set_<x> structured-product
// tool: it authorizes the run, gates the tool by the Agent's declared writes, then
// (when parsing succeeded) writes the normalized doc as the reserved JSON
// artifact and returns okMsg.
func (h *Host) structuredSet(runID, token, tool, name string, doc any, parseErr error, okMsg string) (string, bool) {
	if !h.authorize(runID, token) {
		return tool + " failed: " + h.message(runID, ErrUnauthorized), true
	}
	if !h.nodeToolAllowed(runID, tool) {
		return h.toolDeniedMsg(runID, tool), true
	}
	if parseErr != nil {
		return tool + " failed: " + h.message(runID, parseErr), true
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return tool + " failed: encode result: " + h.message(runID, err), true
	}
	if _, err := h.WriteArtifact(runID, token, h.ActiveNode(runID), name, string(b), "json"); err != nil {
		return tool + " failed: " + h.message(runID, err), true
	}
	return okMsg, false
}

// structuredGet is the shared handler for every get_<x> structured-product
// tool: authorize then return the reserved artifact's raw JSON content.
func (h *Host) structuredGet(runID, token, tool, name string) (string, bool) {
	if !h.authorize(runID, token) {
		return tool + " failed: " + h.message(runID, ErrUnauthorized), true
	}
	if !h.readAllowed(runID, token, name) {
		return h.readDeniedMsg(runID, tool, name), true
	}
	content, err := h.ReadArtifact(runID, token, name)
	if err != nil {
		return h.text(runID, prompts.McpProductMissing, prompts.Args{"Tool": tool, "Name": name}), true
	}
	return content, false
}

// structuredGetter is the get_<x> handler for one structured product.
func structuredGetter(tool, name string) toolHandler {
	return func(h *Host, runID, token string, _ map[string]any) (string, bool) {
		return h.structuredGet(runID, token, tool, name)
	}
}
