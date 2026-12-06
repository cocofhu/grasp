package mcp

import (
	"encoding/json"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// toolSetPlan writes plan.json.
func (h *Host) toolSetPlan(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return "set_plan failed: " + h.message(runID, ErrUnauthorized), true
	}
	if !h.nodeToolAllowed(runID, "set_plan") {
		return h.toolDeniedMsg(runID, "set_plan"), true
	}
	doc, err := parsePlan(args)
	if err != nil {
		return "set_plan failed: " + h.message(runID, err), true
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	if _, err := h.WriteArtifact(runID, token, h.ActiveNode(runID), PlanArtifactName, string(b), "json"); err != nil {
		return "set_plan failed: " + h.message(runID, err), true
	}
	nSub := 0
	for _, g := range doc.Goals {
		nSub += len(g.Subgoals)
	}
	return h.text(runID, prompts.McpPlanOk, prompts.Args{"Goals": len(doc.Goals), "Subgoals": nSub}), false
}

// toolGetPlan returns plan.json.
func (h *Host) toolGetPlan(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return "get_plan failed: " + h.message(runID, ErrUnauthorized), true
	}
	if !h.readAllowed(runID, token, PlanArtifactName) {
		return h.readDeniedMsg(runID, "get_plan", PlanArtifactName), true
	}
	content, err := h.ReadArtifact(runID, token, PlanArtifactName)
	if err != nil {
		return h.text(runID, prompts.McpGetPlanMissing, nil), true
	}
	return content, false
}

// toolUpdatePlanStatus updates one plan item's status, keeping plan.json's writer node.
func (h *Host) toolUpdatePlanStatus(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return "update_plan_status failed: " + h.message(runID, ErrUnauthorized), true
	}
	if !h.nodeToolAllowed(runID, models.ToolUpdatePlanStatus) {
		return h.toolDeniedMsg(runID, models.ToolUpdatePlanStatus), true
	}
	// Any authorized node may advance item status; plan structure stays plan-node-only.
	id := asString(args["id"])
	status := planStatus(asString(args["status"]))
	if id == "" {
		return "update_plan_status failed: 'id' is required", true
	}
	if !validPlanStatus(status) {
		return h.text(runID, prompts.McpPlanStatusInvalid, nil), true
	}
	content, err := h.ReadArtifact(runID, token, PlanArtifactName)
	if err != nil {
		return h.text(runID, prompts.McpPlanStatusNoPlan, nil), true
	}
	var doc planDoc
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return h.text(runID, prompts.McpPlanStatusUnparsable, nil), true
	}
	if !applyPlanStatus(&doc, id, status) {
		return h.text(runID, prompts.McpPlanStatusUnknownItem, prompts.Args{"ID": id}), true
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	// Status backfill must not steal authorship: plan product
	// panels bind plan.json by writer nodeId. implement is only marking
	// progress on the existing run-scoped plan.
	writer := h.artifactWriterNode(runID, token, PlanArtifactName)
	if writer == "" {
		writer = h.ActiveNode(runID)
	}
	if _, err := h.WriteArtifact(runID, token, writer, PlanArtifactName, string(b), "json"); err != nil {
		return "update_plan_status failed: " + h.message(runID, err), true
	}
	return h.text(runID, prompts.McpPlanStatusOk, prompts.Args{"ID": id, "Status": string(status), "Remaining": len(planIncomplete(doc))}), false
}
