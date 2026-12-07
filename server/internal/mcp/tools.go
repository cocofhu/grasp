package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/structured"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/catalog"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"

	"github.com/rs/zerolog/log"
)

const (
	booleanTextTrue = "true"
)

// runTool dispatches a single built-in MCP tool call and returns its result
// text plus an error flag (callTool wraps this into a JSON-RPC response and
// records the trace). Splitting dispatch from transport keeps every tool's
// in/out observable in one place.
func (h *Host) runTool(runID, token, name string, args map[string]any) (string, bool) {
	if isFileTool(name) {
		return h.runFileTool(runID, token, name, args)
	}
	solo := strings.HasPrefix(runID, models.SoloArtifactRunPrefix)
	if solo && workflowOnlyTool(name) {
		return "unknown tool: " + name, true
	}
	if isPageTool(name) {
		return h.runPageTool(runID, token, name, args)
	}
	if name == liveUpdateTool {
		return h.runLiveUpdate(runID, token, args)
	}
	if run, ok := builtinToolHandlers[name]; ok {
		return run(h, runID, token, args)
	}
	return "unknown tool: " + name, true
}

// toolHandler runs one built-in tool. Authorization and capability checks are
// the handler's own, so each tool keeps its exact error wording.
type toolHandler func(h *Host, runID, token string, args map[string]any) (string, bool)

// builtinToolHandlers maps every tool artifactTools declares to its handler,
// plus get_history / read_reference (declared beside their readers) and the
// unlisted upload_image_artifact used by the sandbox artifact-upload CLI.
// File, page and live_update tools are declared and dispatched by their own
// files. TestBuiltinToolsDeclaredAndHandled keeps both sides in sync.
var builtinToolHandlers = map[string]toolHandler{
	// artifacts
	"upload_image_artifact": (*Host).toolUploadImageArtifact,
	"write_artifact":        (*Host).toolWriteArtifact,
	"read_artifact":         (*Host).toolReadArtifact,
	"list_artifacts":        (*Host).toolListArtifacts,
	// interaction
	"ask_question": (*Host).toolAskQuestion,
	"ask_form":     (*Host).toolAskForm,
	// plan
	"set_plan":           (*Host).toolSetPlan,
	"get_plan":           (*Host).toolGetPlan,
	"update_plan_status": (*Host).toolUpdatePlanStatus,
	// history and references
	"get_history":        (*Host).getConversationHistory,
	"read_reference":     (*Host).readReference,
	"list_run_history":   (*Host).toolListRunHistory,
	"get_history_detail": (*Host).toolGetHistoryDetail,
	// structured products
	"set_clarified_requirement": (*Host).toolSetClarifiedRequirement,
	"get_clarified_requirement": structuredGetter("get_clarified_requirement", structured.ClarifiedRequirementArtifactName),
	"set_research":              (*Host).toolSetResearch,
	"get_research":              structuredGetter("get_research", structured.ResearchArtifactName),
	"set_root_cause":            (*Host).toolSetRootCause,
	"get_root_cause":            structuredGetter("get_root_cause", structured.RootCauseArtifactName),
	"set_test_result":           (*Host).toolSetTestResult,
	"get_test_result":           structuredGetter("get_test_result", structured.TestResultArtifactName),
	"set_review":                (*Host).toolSetReview,
	"get_review":                structuredGetter("get_review", structured.ReviewArtifactName),
	"set_implementation_result": (*Host).toolSetImplementationResult,
	"get_implementation_result": structuredGetter("get_implementation_result", structured.ImplementationResultArtifactName),
	"set_merge_request":         (*Host).toolSetMergeRequest,
	"get_merge_request":         structuredGetter("get_merge_request", structured.MergeRequestArtifactName),
	"set_preflight":             (*Host).toolSetPreflight,
	"get_preflight":             structuredGetter("get_preflight", structured.PreflightArtifactName),
	// preview
	"set_preview":          (*Host).toolSetPreview,
	"set_artifact_preview": (*Host).toolSetArtifactPreview,
	// outcome
	"node_complete": (*Host).toolNodeComplete,
}

// toolNodeComplete treats node_complete as unknown during a clarify dialogue
// before the human confirmed it.
func (h *Host) toolNodeComplete(runID, token string, args map[string]any) (string, bool) {
	if h.hideNodeComplete(runID) {
		return "unknown tool: node_complete", true
	}
	return h.nodeComplete(runID, token, args)
}

// nodeComplete records the agent's completion mark for the active node.
// Payload shape is validated by DefaultOutcomeValidator; business RPC is NOT
// invoked here — engine DefaultChecks (artifacts/gates) must pass first, then
// Host.ValidateOutcome runs the full Default→RPC chain at finalize time.
func (h *Host) nodeComplete(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return "node_complete failed: " + h.message(runID, ErrUnauthorized), true
	}
	nodeID := h.ActiveNode(runID)
	if nodeID == "" || nodeID == syntheticScopeNodeMCP {
		return h.text(runID, prompts.McpNodeCompleteNoActiveNode, nil), true
	}
	o, err := ParseNodeOutcome(args)
	if err != nil {
		return "node_complete failed: " + h.message(runID, err), true
	}
	if err := validateHandoff(o, h.ActiveDownstream(runID, nodeID)); err != nil {
		return "node_complete failed: " + h.message(runID, err), true
	}
	// Shape-only default check at mark time (not the full engine DefaultChecks).
	out, verr := (DefaultOutcomeValidator{}).Validate(context.Background(), OutcomeValidateIn{
		RunID: runID, NodeID: nodeID, Outcome: o, Language: h.ActiveLanguage(runID),
	})
	if verr != nil {
		return "node_complete failed: " + h.message(runID, verr), true
	}
	if !out.Accept {
		msg := out.Message
		if msg == "" {
			msg = h.text(runID, prompts.McpOutcomeNotAccepted, nil)
		}
		return "node_complete failed: " + msg, true
	}
	h.storeOutcome(runID, nodeID, o)
	// Best-effort audit artifact (overwrites prior mark for this run).
	if _, err := h.WriteArtifact(runID, token, nodeID, NodeOutcomeArtifactName, OutcomeJSON(o), "json"); err != nil {
		log.Warn().Err(err).Str("run_id", runID).Str("node_id", nodeID).
			Msg("node_complete audit artifact write failed")
	}
	if o.Status == OutcomeFailed {
		errMsg := o.Error
		if errMsg == "" {
			errMsg = o.Summary
		}
		if errMsg == "" {
			errMsg = "agent reported failure"
		}
		return h.text(runID, prompts.McpNodeCompleteFailedOk, prompts.Args{"Error": errMsg}), false
	}
	sum := o.Summary
	if sum == "" {
		sum = "success"
	}
	return h.text(runID, prompts.McpNodeCompleteOk, prompts.Args{"Summary": sum}), false
}

// reviewAgentInReview reports whether the active node is an auto Agent
// currently parked in its post-run review phase.
func (h *Host) reviewAgentInReview(runID string) bool {
	return h.ActiveCaps(runID).ReviewEnabled() && h.InReviewPhase(runID)
}

// nodeToolAllowed gates a tool by the active Agent's capabilities.
func (h *Host) nodeToolAllowed(runID, tool string) bool {
	return toolAllowed(h.ActiveCaps(runID), tool)
}

// parseQuestions coerces the loosely-typed ask_question arguments into
// structured ReactQuestions. Missing ids are filled positionally so the UI can
// key/answer them; options accept either {id,label} objects or bare strings.
func parseQuestions(v any) []models.ReactQuestion {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]models.ReactQuestion, 0, len(raw))
	for qi, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		prompt := asString(m["prompt"])
		if prompt == "" {
			prompt = asString(m["text"])
		}
		if prompt == "" {
			continue
		}
		q := models.ReactQuestion{
			ID:            firstNonEmpty(asString(m["id"]), "q"+strconv.Itoa(qi+1)),
			Prompt:        prompt,
			AllowMultiple: asBool(m["allowMultiple"]),
		}
		if opts, ok := m["options"].([]any); ok {
			recommendedSeen := false
			for oi, o := range opts {
				var opt models.ReactOption
				switch ov := o.(type) {
				case string:
					opt = models.ReactOption{Label: ov}
				case map[string]any:
					opt = models.ReactOption{
						ID:          asString(ov["id"]),
						Label:       firstNonEmpty(asString(ov["label"]), asString(ov["value"])),
						Recommended: asBool(ov["recommended"]),
						DemoHtml:    asString(ov["demoHtml"]),
					}
				default:
					continue
				}
				if opt.Label == "" {
					continue
				}
				if opt.ID == "" {
					opt.ID = "o" + strconv.Itoa(oi+1)
				}
				// Single-select: at most one recommended (keep the first, clear
				// the rest). Multi-select: keep every recommended mark so auto
				// can select the full recommended set.
				if opt.Recommended && !q.AllowMultiple {
					if recommendedSeen {
						opt.Recommended = false
					} else {
						recommendedSeen = true
					}
				}
				q.Options = append(q.Options, opt)
			}
		}
		out = append(out, q)
	}
	return out
}

// parseForms coerces ask_form arguments into ReactForm(s). Accepts either
// top-level fields[] (one form) or forms[] of {title?, fields[]}. Type is
// text|url only (default text). Each field requires name+label.
func parseForms(args map[string]any) []models.ReactForm {
	if args == nil {
		return nil
	}
	if raw, ok := args["forms"].([]any); ok && len(raw) > 0 {
		out := make([]models.ReactForm, 0, len(raw))
		for _, item := range raw {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			f := models.ReactForm{Title: strings.TrimSpace(asString(m["title"]))}
			f.Fields = parseFormFields(m["fields"])
			if len(f.Fields) == 0 {
				continue
			}
			out = append(out, f)
		}
		return out
	}
	fields := parseFormFields(args["fields"])
	if len(fields) == 0 {
		return nil
	}
	return []models.ReactForm{{
		Title:  strings.TrimSpace(asString(args["title"])),
		Fields: fields,
	}}
}

func parseFormFields(v any) []models.ReactFormField {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]models.ReactFormField, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(asString(m["name"]))
		label := strings.TrimSpace(asString(m["label"]))
		if name == "" || label == "" {
			continue
		}
		typ := models.FormFieldType(strings.ToLower(strings.TrimSpace(asString(m["type"]))))
		switch typ {
		case models.FormFieldTypeUnset, models.FormFieldTypeText:
			typ = models.FormFieldTypeText
		case models.FormFieldTypeURL:
			// ok
		default:
			continue // reject password and other types
		}
		why := strings.TrimSpace(asString(m["why"]))
		if why == "" {
			why = strings.TrimSpace(asString(m["reason"]))
		}
		out = append(out, models.ReactFormField{
			Name:        name,
			Label:       label,
			Type:        typ,
			Placeholder: strings.TrimSpace(asString(m["placeholder"])),
			Value:       asString(m["value"]),
			Required:    asBool(m["required"]),
			Why:         why,
		})
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func asBool(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return b == booleanTextTrue || b == "1"
	default:
		return false
	}
}

// asInt coerces a loosely-typed JSON number/string into an int (0 on failure).
func asInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case string:
		i, _ := strconv.Atoi(n)
		return i
	default:
		return 0
	}
}

func artifactTools(l lang.Tag) []map[string]any {
	return catalog.ArtifactTools(l)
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
