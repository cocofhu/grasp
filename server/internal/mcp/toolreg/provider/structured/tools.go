// Package structured binds the structured MCP tools.
package structured

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Actions supplies each tool’s existing operation.
type Actions struct {
	SetClarifiedRequirement api.Handler
	GetClarifiedRequirement api.Handler
	SetRootCause            api.Handler
	GetRootCause            api.Handler
	SetResearch             api.Handler
	GetResearch             api.Handler
	SetTestResult           api.Handler
	GetTestResult           api.Handler
	SetReview               api.Handler
	GetReview               api.Handler
	SetImplementationResult api.Handler
	GetImplementationResult api.Handler
	SetMergeRequest         api.Handler
	GetMergeRequest         api.Handler
	SetPreflight            api.Handler
	GetPreflight            api.Handler
}

func Tools(actions Actions) []api.Tool {
	return []api.Tool{
		{Name: "set_clarified_requirement", Group: api.Base, Call: actions.SetClarifiedRequirement, Metadata: declareSetClarifiedRequirement},
		{Name: "get_clarified_requirement", Group: api.Base, Call: actions.GetClarifiedRequirement, Metadata: declareGetClarifiedRequirement},
		{Name: "set_root_cause", Group: api.Base, Call: actions.SetRootCause, Metadata: declareSetRootCause},
		{Name: "get_root_cause", Group: api.Base, Call: actions.GetRootCause, Metadata: declareGetRootCause},
		{Name: "set_research", Group: api.Base, Call: actions.SetResearch, Metadata: declareSetResearch},
		{Name: "get_research", Group: api.Base, Call: actions.GetResearch, Metadata: declareGetResearch},
		{Name: "set_test_result", Group: api.Base, Call: actions.SetTestResult, Metadata: declareSetTestResult},
		{Name: "get_test_result", Group: api.Base, Call: actions.GetTestResult, Metadata: declareGetTestResult},
		{Name: "set_review", Group: api.Base, Call: actions.SetReview, Metadata: declareSetReview},
		{Name: "get_review", Group: api.Base, Call: actions.GetReview, Metadata: declareGetReview},
		{Name: "set_implementation_result", Group: api.Base, Call: actions.SetImplementationResult, Metadata: declareSetImplementationResult},
		{Name: "get_implementation_result", Group: api.Base, Call: actions.GetImplementationResult, Metadata: declareGetImplementationResult},
		{Name: "set_merge_request", Group: api.Base, Call: actions.SetMergeRequest, Metadata: declareSetMergeRequest},
		{Name: "get_merge_request", Group: api.Base, Call: actions.GetMergeRequest, Metadata: declareGetMergeRequest},
		{Name: "set_preflight", Group: api.Base, Call: actions.SetPreflight, Metadata: declareSetPreflight},
		{Name: "get_preflight", Group: api.Base, Call: actions.GetPreflight, Metadata: declareGetPreflight},
	}
}

func declareSetClarifiedRequirement(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecSetClarifiedRequirement),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title":           api.StringProperty(d(prompts.ToolSpecRequirementTitle)),
				"summary":         api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementSummary)),
				"background":      api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementBackground)),
				"work_kind":       api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementWorkKind)),
				"goals":           api.StringList(d(prompts.ToolSpecSetClarifiedRequirementGoals)),
				"success_metrics": api.StringList(d(prompts.ToolSpecSetClarifiedRequirementSuccessMetrics)),
				"in_scope":        api.StringList(d(prompts.ToolSpecSetClarifiedRequirementInScope)),
				"out_of_scope":    api.StringList(d(prompts.ToolSpecSetClarifiedRequirementOutOfScope)),
				"personas": api.ObjectList(d(prompts.ToolSpecSetClarifiedRequirementPersonas), map[string]any{
					"name":        api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementPersonasItemName)),
					"description": api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementPersonasItemDescription)),
					"goals":       api.StringList(d(prompts.ToolSpecSetClarifiedRequirementPersonasItemGoals)),
				}, "name"),
				"user_scenarios": api.ObjectList(d(prompts.ToolSpecSetClarifiedRequirementUserScenarios), map[string]any{
					"name":    api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementUserScenariosItemName)),
					"actor":   api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementUserScenariosItemActor)),
					"trigger": api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementUserScenariosItemTrigger)),
					"flow":    api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementUserScenariosItemFlow)),
					"outcome": api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementUserScenariosItemOutcome)),
				}, "name"),
				"functional_requirements": api.ObjectList(d(prompts.ToolSpecSetClarifiedRequirementFunctionalRequirements), map[string]any{
					"title":               api.StringProperty(d(prompts.ToolSpecRequirementTitle)),
					"detail":              api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementFunctionalRequirementsItemDetail)),
					"priority":            api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementFunctionalRequirementsItemPriority)),
					"acceptance_criteria": api.StringList(d(prompts.ToolSpecSetClarifiedRequirementFunctionalRequirementsItemAcceptanceCriteria)),
					"scenario_ids":        api.StringList(d(prompts.ToolSpecSetClarifiedRequirementFunctionalRequirementsItemScenarioIds)),
				}, "title", "detail", "acceptance_criteria"),
				"non_functional_requirements": api.ObjectList(d(prompts.ToolSpecSetClarifiedRequirementNonFunctionalRequirements), map[string]any{
					"category": api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementNonFunctionalRequirementsItemCategory)),
					"detail":   api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementNonFunctionalRequirementsItemDetail)),
					"metric":   api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementNonFunctionalRequirementsItemMetric)),
				}, "detail"),
				"external_interfaces": api.ObjectList(d(prompts.ToolSpecSetClarifiedRequirementExternalInterfaces), map[string]any{
					"name":        api.StringProperty(d(prompts.ToolSpecInterfaceName)),
					"kind":        api.StringProperty("user|system|hardware|software|communication"),
					"direction":   api.StringProperty("in|out|both"),
					"description": api.StringProperty(d(prompts.ToolSpecOptionalDescription)),
				}, "name"),
				"data_entities": api.ObjectList(d(prompts.ToolSpecSetClarifiedRequirementDataEntities), map[string]any{
					"name":        api.StringProperty(d(prompts.ToolSpecEntityName)),
					"description": api.StringProperty(d(prompts.ToolSpecOptionalDescription)),
					"attributes":  api.StringList(d(prompts.ToolSpecSetClarifiedRequirementDataEntitiesItemAttributes)),
				}, "name"),
				"business_rules": api.StringList(d(prompts.ToolSpecSetClarifiedRequirementBusinessRules)),
				"edge_cases":     api.StringList(d(prompts.ToolSpecSetClarifiedRequirementEdgeCases)),
				"assumptions":    api.StringList(d(prompts.ToolSpecSetClarifiedRequirementAssumptions)),
				"dependencies":   api.StringList(d(prompts.ToolSpecSetClarifiedRequirementDependencies)),
				"constraints":    api.StringList(d(prompts.ToolSpecSetClarifiedRequirementConstraints)),
				"limitations":    api.StringList(d(prompts.ToolSpecSetClarifiedRequirementLimitations)),
				"risks": api.ObjectList(d(prompts.ToolSpecSetClarifiedRequirementRisks), map[string]any{
					"description": api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementRisksItemDescription)),
					"mitigation":  api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementRisksItemMitigation)),
				}, "description"),
				"glossary": api.ObjectList(d(prompts.ToolSpecSetClarifiedRequirementGlossary), map[string]any{
					"term":       api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementGlossaryItemTerm)),
					"definition": api.StringProperty(d(prompts.ToolSpecSetClarifiedRequirementGlossaryItemDefinition)),
				}, "term", "definition"),
				"open_questions": api.StringList(d(prompts.ToolSpecSetClarifiedRequirementOpenQuestions)),
			},
			"required": []string{
				"title", "summary", "background", "goals", "in_scope", "out_of_scope",
				"functional_requirements", "assumptions", "dependencies", "constraints",
			},
		},
	}
}

func declareGetClarifiedRequirement(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{"description": d(prompts.ToolSpecGetClarifiedRequirement), "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
}

func declareSetRootCause(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecSetRootCause),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title":        api.StringProperty(d(prompts.ToolSpecSetRootCauseTitle)),
				"summary":      api.StringProperty(d(prompts.ToolSpecSetRootCauseSummary)),
				"symptom":      api.StringProperty(d(prompts.ToolSpecSetRootCauseSymptom)),
				"expected":     api.StringProperty(d(prompts.ToolSpecSetRootCauseExpected)),
				"actual":       api.StringProperty(d(prompts.ToolSpecSetRootCauseActual)),
				"reproduction": api.StringList(d(prompts.ToolSpecSetRootCauseReproduction)),
				"impact":       api.StringProperty(d(prompts.ToolSpecSetRootCauseImpact)),
				"root_cause":   api.StringProperty(d(prompts.ToolSpecSetRootCauseRootCause)),
				"evidence": api.ObjectList(d(prompts.ToolSpecSetRootCauseEvidence), map[string]any{
					"title":  api.StringProperty(d(prompts.ToolSpecSetRootCauseEvidenceItemTitle)),
					"detail": api.StringProperty(d(prompts.ToolSpecSetRootCauseEvidenceItemDetail)),
				}, "title", "detail"),
				"diagrams": api.ObjectList(d(prompts.ToolSpecSetRootCauseDiagrams), map[string]any{
					"kind":    api.StringProperty("flowchart|sequence|activity|chart|other"),
					"title":   api.StringProperty(d(prompts.ToolSpecSetRootCauseDiagramsItemTitle)),
					"format":  api.StringProperty(d(prompts.ToolSpecSetRootCauseDiagramsItemFormat)),
					"source":  api.StringProperty(d(prompts.ToolSpecSetRootCauseDiagramsItemSource)),
					"caption": api.StringProperty(d(prompts.ToolSpecSetRootCauseDiagramsItemCaption)),
				}, "source"),
				"ruled_out":            api.StringList(d(prompts.ToolSpecSetRootCauseRuledOut)),
				"contributing_factors": api.StringList(d(prompts.ToolSpecSetRootCauseContributingFactors)),
				"affected_scope":       api.StringProperty(d(prompts.ToolSpecSetRootCauseAffectedScope)),
				"causal_chain":         api.StringProperty(d(prompts.ToolSpecSetRootCauseCausalChain)),
			},
			"required": []string{
				"title", "summary", "symptom", "expected", "actual",
				"reproduction", "impact", "root_cause", "evidence", "diagrams",
			},
		},
	}
}

func declareGetRootCause(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{"description": d(prompts.ToolSpecGetRootCause), "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
}

func declareSetResearch(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecSetResearch),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title":   api.StringProperty(d(prompts.ToolSpecSetResearchTitle)),
				"summary": api.StringProperty(d(prompts.ToolSpecSetResearchSummary)),
				"questions": api.ObjectList(d(prompts.ToolSpecSetResearchQuestions), map[string]any{
					"question": api.StringProperty(d(prompts.ToolSpecSetResearchQuestionsItemQuestion)),
					"answer":   api.StringProperty(d(prompts.ToolSpecSetResearchQuestionsItemAnswer)),
				}, "question"),
				"findings": api.ObjectList(d(prompts.ToolSpecSetResearchFindings), map[string]any{
					"title":  api.StringProperty(d(prompts.ToolSpecSetResearchFindingsItemTitle)),
					"detail": api.StringProperty(d(prompts.ToolSpecOptionalDetails)),
				}, "title"),
				"recommendation": api.StringProperty(d(prompts.ToolSpecSetResearchRecommendation)),
				"references":     api.StringList(d(prompts.ToolSpecSetResearchReferences)),
				"follow_ups":     api.StringList(d(prompts.ToolSpecSetResearchFollowUps)),
			},
			"required": []string{"summary"},
		},
	}
}

func declareGetResearch(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{"description": d(prompts.ToolSpecGetResearch), "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
}

func declareSetTestResult(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecSetTestResult),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"summary": api.StringProperty(d(prompts.ToolSpecSetTestResultSummary)),
				"cases": api.ObjectList(d(prompts.ToolSpecSetTestResultCases), map[string]any{
					"name":   api.StringProperty(d(prompts.ToolSpecSetTestResultCasesItemName)),
					"status": api.StringProperty(d(prompts.ToolSpecSetTestResultCasesItemStatus)),
					"detail": api.StringProperty(d(prompts.ToolSpecSetTestResultCasesItemDetail)),
				}, "name", "status"),
				"defects": api.ObjectList(d(prompts.ToolSpecSetTestResultDefects), map[string]any{
					"title":    api.StringProperty(d(prompts.ToolSpecSetTestResultDefectsItemTitle)),
					"severity": api.StringProperty(d(prompts.ToolSpecSetTestResultDefectsItemSeverity)),
					"detail":   api.StringProperty(d(prompts.ToolSpecOptionalDetails)),
				}, "title"),
				"variances":  api.StringProperty(d(prompts.ToolSpecSetTestResultVariances)),
				"assessment": api.StringProperty(d(prompts.ToolSpecSetTestResultAssessment)),
				"plan_coverage": api.ObjectList(d(prompts.ToolSpecSetTestResultPlanCoverage), map[string]any{
					"plan_id":  api.StringProperty(d(prompts.ToolSpecSetTestResultPlanCoverageItemPlanID)),
					"title":    api.StringProperty(d(prompts.ToolSpecSetTestResultPlanCoverageItemTitle)),
					"passed":   map[string]any{"type": "boolean", "description": d(prompts.ToolSpecSetTestResultPlanCoverageItemPassed)},
					"evidence": api.StringProperty(d(prompts.ToolSpecSetTestResultPlanCoverageItemEvidence)),
					"cases":    api.StringList(d(prompts.ToolSpecSetTestResultPlanCoverageItemCases)),
				}, "plan_id", "passed", "evidence", "cases"),
				"screenshots": api.ObjectList(d(prompts.ToolSpecSetTestResultScreenshots), map[string]any{
					"artifact": api.StringProperty(d(prompts.ToolSpecSetTestResultScreenshotsItemArtifact)),
					"mimeType": api.StringProperty(d(prompts.ToolSpecSetTestResultScreenshotsItemMimeType)),
					"caption":  api.StringProperty(d(prompts.ToolSpecSetTestResultScreenshotsItemCaption)),
				}, "artifact"),
			},
			"required": []string{"summary"},
		},
	}
}

func declareGetTestResult(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{"description": d(prompts.ToolSpecGetTestResult), "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
}

func declareSetReview(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecSetReview),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"summary": api.StringProperty(d(prompts.ToolSpecSetReviewSummary)),
				"verdict": api.StringProperty(d(prompts.ToolSpecSetReviewVerdict)),
				"findings": api.ObjectList(d(prompts.ToolSpecSetReviewFindings), map[string]any{
					"severity":   api.StringProperty("critical|high|medium|low"),
					"file":       api.StringProperty(d(prompts.ToolSpecSetReviewFindingsItemFile)),
					"line":       map[string]any{"type": "integer", "description": d(prompts.ToolSpecSetReviewFindingsItemLine)},
					"title":      api.StringProperty(d(prompts.ToolSpecSetReviewFindingsItemTitle)),
					"detail":     api.StringProperty(d(prompts.ToolSpecOptionalDetails)),
					"suggestion": api.StringProperty(d(prompts.ToolSpecSetReviewFindingsItemSuggestion)),
				}, "title", "severity"),
				"action_items": api.StringList(d(prompts.ToolSpecSetReviewActionItems)),
			},
			"required": []string{"summary", "verdict"},
		},
	}
}

func declareGetReview(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{"description": d(prompts.ToolSpecGetReview), "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
}

func declareSetImplementationResult(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecSetImplementationResult),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"summary":     api.StringProperty(d(prompts.ToolSpecSetImplementationResultSummary)),
				"change_type": api.StringProperty(d(prompts.ToolSpecSetImplementationResultChangeType)),
				"changed_areas": api.ObjectList(d(prompts.ToolSpecSetImplementationResultChangedAreas), map[string]any{
					"title":  api.StringProperty(d(prompts.ToolSpecSetImplementationResultChangedAreasItemTitle)),
					"detail": api.StringProperty(d(prompts.ToolSpecOptionalDetails)),
				}, "title"),
				"tests":            api.StringList(d(prompts.ToolSpecSetImplementationResultTests)),
				"breaking_changes": api.StringList(d(prompts.ToolSpecSetImplementationResultBreakingChanges)),
				"follow_ups":       api.StringList(d(prompts.ToolSpecSetImplementationResultFollowUps)),
			},
			"required": []string{"summary"},
		},
	}
}

func declareGetImplementationResult(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{"description": d(prompts.ToolSpecGetImplementationResult), "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
}

func declareSetMergeRequest(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecSetMergeRequest),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"summary": api.StringProperty(d(prompts.ToolSpecSetMergeRequestSummary)),
				"items": api.ObjectList(d(prompts.ToolSpecSetMergeRequestItem), map[string]any{
					"repo":         api.StringProperty(d(prompts.ToolSpecSetMergeRequestItemItemRepo)),
					"sourceBranch": api.StringProperty(d(prompts.ToolSpecSetMergeRequestItemItemSourceBranch)),
					"targetBranch": api.StringProperty(d(prompts.ToolSpecSetMergeRequestItemItemTargetBranch)),
					"url":          api.StringProperty(d(prompts.ToolSpecSetMergeRequestItemItemURL)),
					"provider":     api.StringProperty("github|gitlab|other"),
					"state":        api.StringProperty("created|reused|merged|unsupported"),
					"note":         api.StringProperty(d(prompts.ToolSpecSetMergeRequestItemItemNote)),
				}, "repo", "sourceBranch", "targetBranch", "provider", "state"),
			},
			"required": []string{"summary", "items"},
		},
	}
}

func declareGetMergeRequest(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{"description": d(prompts.ToolSpecGetMergeRequest), "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
}

func declareSetPreflight(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecSetPreflight),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"summary":   api.StringProperty(d(prompts.ToolSpecSetPreflightSummary)),
				"confirmed": map[string]any{"type": "boolean", "description": d(prompts.ToolSpecSetPreflightConfirmed)},
				"fields": map[string]any{
					"type":        "array",
					"description": d(prompts.ToolSpecSetPreflightFields),
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":         api.StringProperty(d(prompts.ToolSpecSetPreflightFieldsItemName)),
							"label":        api.StringProperty(d(prompts.ToolSpecSetPreflightFieldsItemLabel)),
							"value":        api.StringProperty(d(prompts.ToolSpecSetPreflightFieldsItemValue)),
							"verified":     map[string]any{"type": "boolean", "description": d(prompts.ToolSpecSetPreflightFieldsItemVerified)},
							"verification": api.StringProperty(d(prompts.ToolSpecSetPreflightFieldsItemVerification)),
							"source":       api.StringProperty(d(prompts.ToolSpecSetPreflightFieldsItemSource)),
							"notes":        api.StringProperty(d(prompts.ToolSpecSetPreflightFieldsItemNotes)),
						},
						"required": []string{"name", "value"},
					},
				},
				"unresolved": api.StringList(d(prompts.ToolSpecSetPreflightUnresolved)),
			},
			"required": []string{"summary", "confirmed"},
		},
	}
}

func declareGetPreflight(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{"description": d(prompts.ToolSpecGetPreflight), "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
}
