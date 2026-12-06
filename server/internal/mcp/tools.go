package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/structured"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"

	"github.com/rs/zerolog/log"
)

// DiagnosticToolName returns only a server-defined tool identifier.
func DiagnosticToolName(name string) string {
	if workflowOnlyTool(name) {
		return "unknown"
	}
	if _, known := builtinToolHandlers[name]; known || isPageTool(name) || isFileTool(name) || name == liveUpdateTool {
		return name
	}
	return "unknown"
}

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
	if nodeID == "" || nodeID == "mcp" {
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
		typ := strings.ToLower(strings.TrimSpace(asString(m["type"])))
		switch typ {
		case "", "text":
			typ = "text"
		case "url":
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
		return b == "true" || b == "1"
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
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	strProp := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	strList := func(desc string) map[string]any {
		return map[string]any{"type": "array", "description": desc, "items": map[string]any{"type": "string"}}
	}
	objList := func(desc string, props map[string]any, required ...string) map[string]any {
		item := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			item["required"] = required
		}
		return map[string]any{"type": "array", "description": desc, "items": item}
	}
	getTool := func(name, desc string) map[string]any {
		return map[string]any{"name": name, "description": desc,
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
	}
	planDiagramSchema := func() map[string]any {
		return map[string]any{
			"type":        "object",
			"description": d(prompts.ToolSpecPlanDiagram),
			"properties": map[string]any{
				"kind":              strProp(d(prompts.ToolSpecPlanDiagramKind)),
				"title":             strProp(d(prompts.ToolSpecPlanDiagramTitle)),
				"scope":             strProp(d(prompts.ToolSpecPlanDiagramScope)),
				"format":            strProp(d(prompts.ToolSpecPlanDiagramFormat)),
				"source":            strProp(d(prompts.ToolSpecPlanDiagramSource)),
				"fallback_artifact": strProp(d(prompts.ToolSpecPlanDiagramFallbackArtifact)),
				"caption":           strProp(d(prompts.ToolSpecPlanDiagramCaption)),
			},
			"required": []string{"source"},
		}
	}
	planDiagramsSchema := func() map[string]any {
		return map[string]any{
			"type":        "array",
			"description": d(prompts.ToolSpecPlanDiagrams),
			"items":       planDiagramSchema(),
		}
	}
	return []map[string]any{
		{
			"name":        "write_artifact",
			"description": d(prompts.ToolSpecWriteArtifact),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":    strProp(d(prompts.ToolSpecWriteArtifactName)),
					"content": strProp(d(prompts.ToolSpecWriteArtifactContent)),
					"kind":    strProp(d(prompts.ToolSpecWriteArtifactKind)),
				},
				"required": []string{"name", "content"},
			},
		},
		{
			"name":        "read_artifact",
			"description": d(prompts.ToolSpecReadArtifact),
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"name": strProp(d(prompts.ToolSpecReadArtifactName))},
				"required":   []string{"name"},
			},
		},
		{
			"name":        "list_artifacts",
			"description": d(prompts.ToolSpecListArtifacts),
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "list_run_history",
			"description": d(prompts.ToolSpecListRunHistory),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"all":           map[string]any{"type": "boolean", "description": d(prompts.ToolSpecListRunHistoryAll)},
					"only_feedback": map[string]any{"type": "boolean", "description": d(prompts.ToolSpecListRunHistoryOnlyFeedback)},
					"node_id":       strProp(d(prompts.ToolSpecListRunHistoryNodeID)),
				},
			},
		},
		{
			"name":        "get_history_detail",
			"description": d(prompts.ToolSpecGetHistoryDetail),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"node_id":     strProp(d(prompts.ToolSpecGetHistoryDetailNodeID)),
					"iteration":   map[string]any{"type": "integer", "description": d(prompts.ToolSpecGetHistoryDetailIteration)},
					"include_log": map[string]any{"type": "boolean", "description": d(prompts.ToolSpecGetHistoryDetailIncludeLog)},
				},
				"required": []string{"node_id"},
			},
		},
		{
			"name":        "ask_question",
			"description": d(prompts.ToolSpecAskQuestion),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"questions": map[string]any{
						"type":        "array",
						"description": d(prompts.ToolSpecAskQuestionQuestions),
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"id":     strProp(d(prompts.ToolSpecAskQuestionQuestionsItemID)),
								"prompt": strProp(d(prompts.ToolSpecAskQuestionQuestionsItemPrompt)),
								"options": map[string]any{
									"type":        "array",
									"description": d(prompts.ToolSpecAskQuestionQuestionsItemOptions),
									"items": map[string]any{
										"type": "object",
										"properties": map[string]any{
											"id":          strProp(d(prompts.ToolSpecAskQuestionQuestionsItemOptionsItemID)),
											"label":       strProp(d(prompts.ToolSpecAskQuestionQuestionsItemOptionsItemLabel)),
											"recommended": map[string]any{"type": "boolean", "description": d(prompts.ToolSpecAskQuestionQuestionsItemOptionsItemRecommended)},
											"demoHtml":    strProp(d(prompts.ToolSpecAskQuestionQuestionsItemOptionsItemDemoHtml)),
										},
									},
								},
								"allowMultiple": map[string]any{"type": "boolean", "description": d(prompts.ToolSpecAskQuestionQuestionsItemAllowMultiple)},
							},
							"required": []string{"prompt", "options"},
						},
					},
				},
				"required": []string{"questions"},
			},
		},
		{
			"name":        "ask_form",
			"description": d(prompts.ToolSpecAskForm),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title": strProp(d(prompts.ToolSpecAskFormTitle)),
					"fields": map[string]any{
						"type":        "array",
						"description": d(prompts.ToolSpecAskFormFields),
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name":        strProp(d(prompts.ToolSpecAskFormFieldsItemName)),
								"label":       strProp(d(prompts.ToolSpecAskFormFieldsItemLabel)),
								"type":        strProp(d(prompts.ToolSpecAskFormFieldsItemType)),
								"required":    map[string]any{"type": "boolean", "description": d(prompts.ToolSpecAskFormFieldsItemRequired)},
								"placeholder": strProp(d(prompts.ToolSpecAskFormFieldsItemPlaceholder)),
								"value":       strProp(d(prompts.ToolSpecAskFormFieldsItemValue)),
								"why":         strProp(d(prompts.ToolSpecAskFormFieldsItemWhy)),
							},
							"required": []string{"name", "label"},
						},
					},
				},
				"required": []string{"fields"},
			},
		},
		{
			"name":        "set_plan",
			"description": d(prompts.ToolSpecSetPlan),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title": strProp(d(prompts.ToolSpecSetPlanTitle)),
					"architecture": map[string]any{
						"type":        "object",
						"description": d(prompts.ToolSpecSetPlanArchitecture),
						"properties": map[string]any{
							"summary":  strProp(d(prompts.ToolSpecSetPlanArchitectureSummary)),
							"diagrams": planDiagramsSchema(),
						},
					},
					"data_design": map[string]any{
						"type":        "object",
						"description": d(prompts.ToolSpecSetPlanDataDesign),
						"properties": map[string]any{
							"summary": strProp(d(prompts.ToolSpecSetPlanDataDesignSummary)),
							"entities": map[string]any{
								"type": "array",
								"items": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"name": strProp(d(prompts.ToolSpecEntityName)),
										"fields": map[string]any{
											"type":        "array",
											"description": d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFields),
											"items": map[string]any{
												"type": "object",
												"properties": map[string]any{
													"name":        strProp(d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFieldsItemName)),
													"type":        strProp(d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFieldsItemType)),
													"pk":          map[string]any{"type": "boolean", "description": d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFieldsItemPk)},
													"nullable":    map[string]any{"type": "boolean", "description": d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFieldsItemNullable)},
													"fk":          strProp(d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFieldsItemFk)),
													"description": strProp(d(prompts.ToolSpecOptionalDescription)),
												},
												"required": []string{"name", "type"},
											},
										},
										"description":   strProp(d(prompts.ToolSpecOptionalDescription)),
										"relationships": strList(d(prompts.ToolSpecSetPlanDataDesignEntitiesItemRelationships)),
									},
									"required": []string{"name"},
								},
							},
							"relationships": strList(d(prompts.ToolSpecSetPlanDataDesignRelationships)),
							"diagrams":      planDiagramsSchema(),
						},
					},
					"interfaces": map[string]any{
						"type":        "array",
						"description": d(prompts.ToolSpecSetPlanInterfaces),
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name":      strProp(d(prompts.ToolSpecInterfaceName)),
								"kind":      strProp(d(prompts.ToolSpecSetPlanInterfacesItemKind)),
								"direction": strProp(d(prompts.ToolSpecSetPlanInterfacesItemDirection)),
								"summary":   strProp(d(prompts.ToolSpecSetPlanInterfacesItemSummary)),
								"detail":    strProp(d(prompts.ToolSpecOptionalDetail)),
								"diagrams":  planDiagramsSchema(),
							},
							"required": []string{"name"},
						},
					},
					"components": map[string]any{
						"type":        "array",
						"description": d(prompts.ToolSpecSetPlanComponents),
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name":           strProp(d(prompts.ToolSpecSetPlanComponentsItemName)),
								"responsibility": strProp(d(prompts.ToolSpecSetPlanComponentsItemResponsibility)),
								"dependencies":   strList(d(prompts.ToolSpecSetPlanComponentsItemDependencies)),
								"detail":         strProp(d(prompts.ToolSpecOptionalDetail)),
								"diagrams":       planDiagramsSchema(),
							},
							"required": []string{"name"},
						},
					},
					"interaction": map[string]any{
						"type":        "object",
						"description": d(prompts.ToolSpecSetPlanInteraction),
						"properties": map[string]any{
							"summary":  strProp(d(prompts.ToolSpecSetPlanInteractionSummary)),
							"diagrams": planDiagramsSchema(),
						},
					},
					"test_design": strProp(d(prompts.ToolSpecSetPlanTestDesign)),
					"goals": map[string]any{
						"type":        "array",
						"description": d(prompts.ToolSpecSetPlanGoals),
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"title":  strProp(d(prompts.ToolSpecSetPlanGoalsItemTitle)),
								"detail": strProp(d(prompts.ToolSpecSetPlanGoalsItemDetail)),
								"subgoals": map[string]any{
									"type":        "array",
									"description": d(prompts.ToolSpecSetPlanGoalsItemSubgoals),
									"items": map[string]any{
										"type": "object",
										"properties": map[string]any{
											"title":  strProp(d(prompts.ToolSpecSetPlanGoalsItemSubgoalsItemTitle)),
											"detail": strProp(d(prompts.ToolSpecSetPlanGoalsItemSubgoalsItemDetail)),
										},
										"required": []string{"title"},
									},
								},
							},
							"required": []string{"title"},
						},
					},
				},
				"required": []string{"goals"},
			},
		},
		{
			"name":        "get_plan",
			"description": d(prompts.ToolSpecGetPlan),
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "update_plan_status",
			"description": d(prompts.ToolSpecUpdatePlanStatus),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":     strProp(d(prompts.ToolSpecUpdatePlanStatusID)),
					"status": strProp("pending|in_progress|done"),
				},
				"required": []string{"id", "status"},
			},
		},
		{
			"name":        "set_clarified_requirement",
			"description": d(prompts.ToolSpecSetClarifiedRequirement),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":           strProp(d(prompts.ToolSpecRequirementTitle)),
					"summary":         strProp(d(prompts.ToolSpecSetClarifiedRequirementSummary)),
					"background":      strProp(d(prompts.ToolSpecSetClarifiedRequirementBackground)),
					"work_kind":       strProp(d(prompts.ToolSpecSetClarifiedRequirementWorkKind)),
					"goals":           strList(d(prompts.ToolSpecSetClarifiedRequirementGoals)),
					"success_metrics": strList(d(prompts.ToolSpecSetClarifiedRequirementSuccessMetrics)),
					"in_scope":        strList(d(prompts.ToolSpecSetClarifiedRequirementInScope)),
					"out_of_scope":    strList(d(prompts.ToolSpecSetClarifiedRequirementOutOfScope)),
					"personas": objList(d(prompts.ToolSpecSetClarifiedRequirementPersonas), map[string]any{
						"name":        strProp(d(prompts.ToolSpecSetClarifiedRequirementPersonasItemName)),
						"description": strProp(d(prompts.ToolSpecSetClarifiedRequirementPersonasItemDescription)),
						"goals":       strList(d(prompts.ToolSpecSetClarifiedRequirementPersonasItemGoals)),
					}, "name"),
					"user_scenarios": objList(d(prompts.ToolSpecSetClarifiedRequirementUserScenarios), map[string]any{
						"name":    strProp(d(prompts.ToolSpecSetClarifiedRequirementUserScenariosItemName)),
						"actor":   strProp(d(prompts.ToolSpecSetClarifiedRequirementUserScenariosItemActor)),
						"trigger": strProp(d(prompts.ToolSpecSetClarifiedRequirementUserScenariosItemTrigger)),
						"flow":    strProp(d(prompts.ToolSpecSetClarifiedRequirementUserScenariosItemFlow)),
						"outcome": strProp(d(prompts.ToolSpecSetClarifiedRequirementUserScenariosItemOutcome)),
					}, "name"),
					"functional_requirements": objList(d(prompts.ToolSpecSetClarifiedRequirementFunctionalRequirements), map[string]any{
						"title":               strProp(d(prompts.ToolSpecRequirementTitle)),
						"detail":              strProp(d(prompts.ToolSpecSetClarifiedRequirementFunctionalRequirementsItemDetail)),
						"priority":            strProp(d(prompts.ToolSpecSetClarifiedRequirementFunctionalRequirementsItemPriority)),
						"acceptance_criteria": strList(d(prompts.ToolSpecSetClarifiedRequirementFunctionalRequirementsItemAcceptanceCriteria)),
						"scenario_ids":        strList(d(prompts.ToolSpecSetClarifiedRequirementFunctionalRequirementsItemScenarioIds)),
					}, "title", "detail", "acceptance_criteria"),
					"non_functional_requirements": objList(d(prompts.ToolSpecSetClarifiedRequirementNonFunctionalRequirements), map[string]any{
						"category": strProp(d(prompts.ToolSpecSetClarifiedRequirementNonFunctionalRequirementsItemCategory)),
						"detail":   strProp(d(prompts.ToolSpecSetClarifiedRequirementNonFunctionalRequirementsItemDetail)),
						"metric":   strProp(d(prompts.ToolSpecSetClarifiedRequirementNonFunctionalRequirementsItemMetric)),
					}, "detail"),
					"external_interfaces": objList(d(prompts.ToolSpecSetClarifiedRequirementExternalInterfaces), map[string]any{
						"name":        strProp(d(prompts.ToolSpecInterfaceName)),
						"kind":        strProp("user|system|hardware|software|communication"),
						"direction":   strProp("in|out|both"),
						"description": strProp(d(prompts.ToolSpecOptionalDescription)),
					}, "name"),
					"data_entities": objList(d(prompts.ToolSpecSetClarifiedRequirementDataEntities), map[string]any{
						"name":        strProp(d(prompts.ToolSpecEntityName)),
						"description": strProp(d(prompts.ToolSpecOptionalDescription)),
						"attributes":  strList(d(prompts.ToolSpecSetClarifiedRequirementDataEntitiesItemAttributes)),
					}, "name"),
					"business_rules": strList(d(prompts.ToolSpecSetClarifiedRequirementBusinessRules)),
					"edge_cases":     strList(d(prompts.ToolSpecSetClarifiedRequirementEdgeCases)),
					"assumptions":    strList(d(prompts.ToolSpecSetClarifiedRequirementAssumptions)),
					"dependencies":   strList(d(prompts.ToolSpecSetClarifiedRequirementDependencies)),
					"constraints":    strList(d(prompts.ToolSpecSetClarifiedRequirementConstraints)),
					"limitations":    strList(d(prompts.ToolSpecSetClarifiedRequirementLimitations)),
					"risks": objList(d(prompts.ToolSpecSetClarifiedRequirementRisks), map[string]any{
						"description": strProp(d(prompts.ToolSpecSetClarifiedRequirementRisksItemDescription)),
						"mitigation":  strProp(d(prompts.ToolSpecSetClarifiedRequirementRisksItemMitigation)),
					}, "description"),
					"glossary": objList(d(prompts.ToolSpecSetClarifiedRequirementGlossary), map[string]any{
						"term":       strProp(d(prompts.ToolSpecSetClarifiedRequirementGlossaryItemTerm)),
						"definition": strProp(d(prompts.ToolSpecSetClarifiedRequirementGlossaryItemDefinition)),
					}, "term", "definition"),
					"open_questions": strList(d(prompts.ToolSpecSetClarifiedRequirementOpenQuestions)),
				},
				"required": []string{
					"title", "summary", "background", "goals", "in_scope", "out_of_scope",
					"functional_requirements", "assumptions", "dependencies", "constraints",
				},
			},
		},
		getTool("get_clarified_requirement", d(prompts.ToolSpecGetClarifiedRequirement)),
		{
			"name":        "set_root_cause",
			"description": d(prompts.ToolSpecSetRootCause),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":        strProp(d(prompts.ToolSpecSetRootCauseTitle)),
					"summary":      strProp(d(prompts.ToolSpecSetRootCauseSummary)),
					"symptom":      strProp(d(prompts.ToolSpecSetRootCauseSymptom)),
					"expected":     strProp(d(prompts.ToolSpecSetRootCauseExpected)),
					"actual":       strProp(d(prompts.ToolSpecSetRootCauseActual)),
					"reproduction": strList(d(prompts.ToolSpecSetRootCauseReproduction)),
					"impact":       strProp(d(prompts.ToolSpecSetRootCauseImpact)),
					"root_cause":   strProp(d(prompts.ToolSpecSetRootCauseRootCause)),
					"evidence": objList(d(prompts.ToolSpecSetRootCauseEvidence), map[string]any{
						"title":  strProp(d(prompts.ToolSpecSetRootCauseEvidenceItemTitle)),
						"detail": strProp(d(prompts.ToolSpecSetRootCauseEvidenceItemDetail)),
					}, "title", "detail"),
					"diagrams": objList(d(prompts.ToolSpecSetRootCauseDiagrams), map[string]any{
						"kind":    strProp("flowchart|sequence|activity|chart|other"),
						"title":   strProp(d(prompts.ToolSpecSetRootCauseDiagramsItemTitle)),
						"format":  strProp(d(prompts.ToolSpecSetRootCauseDiagramsItemFormat)),
						"source":  strProp(d(prompts.ToolSpecSetRootCauseDiagramsItemSource)),
						"caption": strProp(d(prompts.ToolSpecSetRootCauseDiagramsItemCaption)),
					}, "source"),
					"ruled_out":            strList(d(prompts.ToolSpecSetRootCauseRuledOut)),
					"contributing_factors": strList(d(prompts.ToolSpecSetRootCauseContributingFactors)),
					"affected_scope":       strProp(d(prompts.ToolSpecSetRootCauseAffectedScope)),
					"causal_chain":         strProp(d(prompts.ToolSpecSetRootCauseCausalChain)),
				},
				"required": []string{
					"title", "summary", "symptom", "expected", "actual",
					"reproduction", "impact", "root_cause", "evidence", "diagrams",
				},
			},
		},
		getTool("get_root_cause", d(prompts.ToolSpecGetRootCause)),
		{
			"name":        "set_research",
			"description": d(prompts.ToolSpecSetResearch),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":   strProp(d(prompts.ToolSpecSetResearchTitle)),
					"summary": strProp(d(prompts.ToolSpecSetResearchSummary)),
					"questions": objList(d(prompts.ToolSpecSetResearchQuestions), map[string]any{
						"question": strProp(d(prompts.ToolSpecSetResearchQuestionsItemQuestion)),
						"answer":   strProp(d(prompts.ToolSpecSetResearchQuestionsItemAnswer)),
					}, "question"),
					"findings": objList(d(prompts.ToolSpecSetResearchFindings), map[string]any{
						"title":  strProp(d(prompts.ToolSpecSetResearchFindingsItemTitle)),
						"detail": strProp(d(prompts.ToolSpecOptionalDetails)),
					}, "title"),
					"recommendation": strProp(d(prompts.ToolSpecSetResearchRecommendation)),
					"references":     strList(d(prompts.ToolSpecSetResearchReferences)),
					"follow_ups":     strList(d(prompts.ToolSpecSetResearchFollowUps)),
				},
				"required": []string{"summary"},
			},
		},
		getTool("get_research", d(prompts.ToolSpecGetResearch)),
		{
			"name":        "set_test_result",
			"description": d(prompts.ToolSpecSetTestResult),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"summary": strProp(d(prompts.ToolSpecSetTestResultSummary)),
					"cases": objList(d(prompts.ToolSpecSetTestResultCases), map[string]any{
						"name":   strProp(d(prompts.ToolSpecSetTestResultCasesItemName)),
						"status": strProp(d(prompts.ToolSpecSetTestResultCasesItemStatus)),
						"detail": strProp(d(prompts.ToolSpecSetTestResultCasesItemDetail)),
					}, "name", "status"),
					"defects": objList(d(prompts.ToolSpecSetTestResultDefects), map[string]any{
						"title":    strProp(d(prompts.ToolSpecSetTestResultDefectsItemTitle)),
						"severity": strProp(d(prompts.ToolSpecSetTestResultDefectsItemSeverity)),
						"detail":   strProp(d(prompts.ToolSpecOptionalDetails)),
					}, "title"),
					"variances":  strProp(d(prompts.ToolSpecSetTestResultVariances)),
					"assessment": strProp(d(prompts.ToolSpecSetTestResultAssessment)),
					"plan_coverage": objList(d(prompts.ToolSpecSetTestResultPlanCoverage), map[string]any{
						"plan_id":  strProp(d(prompts.ToolSpecSetTestResultPlanCoverageItemPlanID)),
						"title":    strProp(d(prompts.ToolSpecSetTestResultPlanCoverageItemTitle)),
						"passed":   map[string]any{"type": "boolean", "description": d(prompts.ToolSpecSetTestResultPlanCoverageItemPassed)},
						"evidence": strProp(d(prompts.ToolSpecSetTestResultPlanCoverageItemEvidence)),
						"cases":    strList(d(prompts.ToolSpecSetTestResultPlanCoverageItemCases)),
					}, "plan_id", "passed", "evidence", "cases"),
					"screenshots": objList(d(prompts.ToolSpecSetTestResultScreenshots), map[string]any{
						"artifact": strProp(d(prompts.ToolSpecSetTestResultScreenshotsItemArtifact)),
						"mimeType": strProp(d(prompts.ToolSpecSetTestResultScreenshotsItemMimeType)),
						"caption":  strProp(d(prompts.ToolSpecSetTestResultScreenshotsItemCaption)),
					}, "artifact"),
				},
				"required": []string{"summary"},
			},
		},
		getTool("get_test_result", d(prompts.ToolSpecGetTestResult)),
		{
			"name":        "set_review",
			"description": d(prompts.ToolSpecSetReview),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"summary": strProp(d(prompts.ToolSpecSetReviewSummary)),
					"verdict": strProp(d(prompts.ToolSpecSetReviewVerdict)),
					"findings": objList(d(prompts.ToolSpecSetReviewFindings), map[string]any{
						"severity":   strProp("critical|high|medium|low"),
						"file":       strProp(d(prompts.ToolSpecSetReviewFindingsItemFile)),
						"line":       map[string]any{"type": "integer", "description": d(prompts.ToolSpecSetReviewFindingsItemLine)},
						"title":      strProp(d(prompts.ToolSpecSetReviewFindingsItemTitle)),
						"detail":     strProp(d(prompts.ToolSpecOptionalDetails)),
						"suggestion": strProp(d(prompts.ToolSpecSetReviewFindingsItemSuggestion)),
					}, "title", "severity"),
					"action_items": strList(d(prompts.ToolSpecSetReviewActionItems)),
				},
				"required": []string{"summary", "verdict"},
			},
		},
		getTool("get_review", d(prompts.ToolSpecGetReview)),
		{
			"name":        "set_implementation_result",
			"description": d(prompts.ToolSpecSetImplementationResult),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"summary":     strProp(d(prompts.ToolSpecSetImplementationResultSummary)),
					"change_type": strProp(d(prompts.ToolSpecSetImplementationResultChangeType)),
					"changed_areas": objList(d(prompts.ToolSpecSetImplementationResultChangedAreas), map[string]any{
						"title":  strProp(d(prompts.ToolSpecSetImplementationResultChangedAreasItemTitle)),
						"detail": strProp(d(prompts.ToolSpecOptionalDetails)),
					}, "title"),
					"tests":            strList(d(prompts.ToolSpecSetImplementationResultTests)),
					"breaking_changes": strList(d(prompts.ToolSpecSetImplementationResultBreakingChanges)),
					"follow_ups":       strList(d(prompts.ToolSpecSetImplementationResultFollowUps)),
				},
				"required": []string{"summary"},
			},
		},
		getTool("get_implementation_result", d(prompts.ToolSpecGetImplementationResult)),
		{
			"name":        "set_merge_request",
			"description": d(prompts.ToolSpecSetMergeRequest),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"summary": strProp(d(prompts.ToolSpecSetMergeRequestSummary)),
					"items": objList(d(prompts.ToolSpecSetMergeRequestItem), map[string]any{
						"repo":         strProp(d(prompts.ToolSpecSetMergeRequestItemItemRepo)),
						"sourceBranch": strProp(d(prompts.ToolSpecSetMergeRequestItemItemSourceBranch)),
						"targetBranch": strProp(d(prompts.ToolSpecSetMergeRequestItemItemTargetBranch)),
						"url":          strProp(d(prompts.ToolSpecSetMergeRequestItemItemURL)),
						"provider":     strProp("github|gitlab|other"),
						"state":        strProp("created|reused|merged|unsupported"),
						"note":         strProp(d(prompts.ToolSpecSetMergeRequestItemItemNote)),
					}, "repo", "sourceBranch", "targetBranch", "provider", "state"),
				},
				"required": []string{"summary", "items"},
			},
		},
		getTool("get_merge_request", d(prompts.ToolSpecGetMergeRequest)),
		{
			"name":        "set_preflight",
			"description": d(prompts.ToolSpecSetPreflight),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"summary":   strProp(d(prompts.ToolSpecSetPreflightSummary)),
					"confirmed": map[string]any{"type": "boolean", "description": d(prompts.ToolSpecSetPreflightConfirmed)},
					"fields": map[string]any{
						"type":        "array",
						"description": d(prompts.ToolSpecSetPreflightFields),
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name":         strProp(d(prompts.ToolSpecSetPreflightFieldsItemName)),
								"label":        strProp(d(prompts.ToolSpecSetPreflightFieldsItemLabel)),
								"value":        strProp(d(prompts.ToolSpecSetPreflightFieldsItemValue)),
								"verified":     map[string]any{"type": "boolean", "description": d(prompts.ToolSpecSetPreflightFieldsItemVerified)},
								"verification": strProp(d(prompts.ToolSpecSetPreflightFieldsItemVerification)),
								"source":       strProp(d(prompts.ToolSpecSetPreflightFieldsItemSource)),
								"notes":        strProp(d(prompts.ToolSpecSetPreflightFieldsItemNotes)),
							},
							"required": []string{"name", "value"},
						},
					},
					"unresolved": strList(d(prompts.ToolSpecSetPreflightUnresolved)),
				},
				"required": []string{"summary", "confirmed"},
			},
		},
		getTool("get_preflight", d(prompts.ToolSpecGetPreflight)),
		{
			"name":        "set_preview",
			"description": d(prompts.ToolSpecSetPreview),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"port":  map[string]any{"type": "integer", "description": d(prompts.ToolSpecSetPreviewPort)},
					"url":   strProp(d(prompts.ToolSpecSetPreviewURL)),
					"label": strProp(d(prompts.ToolSpecSetPreviewLabel)),
				},
			},
		},
		{
			"name":        "set_artifact_preview",
			"description": d(prompts.ToolSpecSetArtifactPreview),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": strProp(d(prompts.ToolSpecSetArtifactPreviewName)),
				},
				"required": []string{"name"},
			},
		},
		{
			"name":        "node_complete",
			"description": d(prompts.ToolSpecNodeComplete),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"status":  strProp(d(prompts.ToolSpecNodeCompleteStatus)),
					"summary": strProp(d(prompts.ToolSpecNodeCompleteSummary)),
					"error":   strProp(d(prompts.ToolSpecNodeCompleteError)),
					"handoff": strProp(d(prompts.ToolSpecNodeCompleteHandoff)),
					"outputs": map[string]any{
						"type":        "object",
						"description": d(prompts.ToolSpecNodeCompleteOutputs),
					},
					"checks": objList(d(prompts.ToolSpecNodeCompleteChecks), map[string]any{
						"name":   strProp(d(prompts.ToolSpecNodeCompleteChecksItemName)),
						"passed": map[string]any{"type": "boolean", "description": d(prompts.ToolSpecNodeCompleteChecksItemPassed)},
						"detail": strProp(d(prompts.ToolSpecOptionalDescription)),
					}, "name", "passed"),
				},
				"required": []string{"status"},
			},
		},
	}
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
