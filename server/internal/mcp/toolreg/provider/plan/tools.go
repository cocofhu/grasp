// Package plan binds the plan MCP tools.
package plan

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Actions supplies each tool’s existing operation.
type Actions struct {
	SetPlan          api.Handler
	GetPlan          api.Handler
	UpdatePlanStatus api.Handler
}

func Tools(actions Actions) []api.Tool {
	return []api.Tool{
		{Name: "set_plan", Group: api.Base, Call: actions.SetPlan, Metadata: declareSetPlan},
		{Name: "get_plan", Group: api.Base, Call: actions.GetPlan, Metadata: declareGetPlan},
		{Name: "update_plan_status", Group: api.Base, Call: actions.UpdatePlanStatus, Metadata: declareUpdatePlanStatus},
	}
}

func declareSetPlan(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	planDiagramSchema := func() map[string]any {
		return map[string]any{
			"type":        "object",
			"description": d(prompts.ToolSpecPlanDiagram),
			"properties": map[string]any{
				"kind":              api.StringProperty(d(prompts.ToolSpecPlanDiagramKind)),
				"title":             api.StringProperty(d(prompts.ToolSpecPlanDiagramTitle)),
				"scope":             api.StringProperty(d(prompts.ToolSpecPlanDiagramScope)),
				"format":            api.StringProperty(d(prompts.ToolSpecPlanDiagramFormat)),
				"source":            api.StringProperty(d(prompts.ToolSpecPlanDiagramSource)),
				"fallback_artifact": api.StringProperty(d(prompts.ToolSpecPlanDiagramFallbackArtifact)),
				"caption":           api.StringProperty(d(prompts.ToolSpecPlanDiagramCaption)),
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
	return map[string]any{

		"description": d(prompts.ToolSpecSetPlan),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title": api.StringProperty(d(prompts.ToolSpecSetPlanTitle)),
				"architecture": map[string]any{
					"type":        "object",
					"description": d(prompts.ToolSpecSetPlanArchitecture),
					"properties": map[string]any{
						"summary":  api.StringProperty(d(prompts.ToolSpecSetPlanArchitectureSummary)),
						"diagrams": planDiagramsSchema(),
					},
				},
				"data_design": map[string]any{
					"type":        "object",
					"description": d(prompts.ToolSpecSetPlanDataDesign),
					"properties": map[string]any{
						"summary": api.StringProperty(d(prompts.ToolSpecSetPlanDataDesignSummary)),
						"entities": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"name": api.StringProperty(d(prompts.ToolSpecEntityName)),
									"fields": map[string]any{
										"type":        "array",
										"description": d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFields),
										"items": map[string]any{
											"type": "object",
											"properties": map[string]any{
												"name":        api.StringProperty(d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFieldsItemName)),
												"type":        api.StringProperty(d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFieldsItemType)),
												"pk":          map[string]any{"type": "boolean", "description": d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFieldsItemPk)},
												"nullable":    map[string]any{"type": "boolean", "description": d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFieldsItemNullable)},
												"fk":          api.StringProperty(d(prompts.ToolSpecSetPlanDataDesignEntitiesItemFieldsItemFk)),
												"description": api.StringProperty(d(prompts.ToolSpecOptionalDescription)),
											},
											"required": []string{"name", "type"},
										},
									},
									"description":   api.StringProperty(d(prompts.ToolSpecOptionalDescription)),
									"relationships": api.StringList(d(prompts.ToolSpecSetPlanDataDesignEntitiesItemRelationships)),
								},
								"required": []string{"name"},
							},
						},
						"relationships": api.StringList(d(prompts.ToolSpecSetPlanDataDesignRelationships)),
						"diagrams":      planDiagramsSchema(),
					},
				},
				"interfaces": map[string]any{
					"type":        "array",
					"description": d(prompts.ToolSpecSetPlanInterfaces),
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":      api.StringProperty(d(prompts.ToolSpecInterfaceName)),
							"kind":      api.StringProperty(d(prompts.ToolSpecSetPlanInterfacesItemKind)),
							"direction": api.StringProperty(d(prompts.ToolSpecSetPlanInterfacesItemDirection)),
							"summary":   api.StringProperty(d(prompts.ToolSpecSetPlanInterfacesItemSummary)),
							"detail":    api.StringProperty(d(prompts.ToolSpecOptionalDetail)),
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
							"name":           api.StringProperty(d(prompts.ToolSpecSetPlanComponentsItemName)),
							"responsibility": api.StringProperty(d(prompts.ToolSpecSetPlanComponentsItemResponsibility)),
							"dependencies":   api.StringList(d(prompts.ToolSpecSetPlanComponentsItemDependencies)),
							"detail":         api.StringProperty(d(prompts.ToolSpecOptionalDetail)),
							"diagrams":       planDiagramsSchema(),
						},
						"required": []string{"name"},
					},
				},
				"interaction": map[string]any{
					"type":        "object",
					"description": d(prompts.ToolSpecSetPlanInteraction),
					"properties": map[string]any{
						"summary":  api.StringProperty(d(prompts.ToolSpecSetPlanInteractionSummary)),
						"diagrams": planDiagramsSchema(),
					},
				},
				"test_design": api.StringProperty(d(prompts.ToolSpecSetPlanTestDesign)),
				"goals": map[string]any{
					"type":        "array",
					"description": d(prompts.ToolSpecSetPlanGoals),
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"title":  api.StringProperty(d(prompts.ToolSpecSetPlanGoalsItemTitle)),
							"detail": api.StringProperty(d(prompts.ToolSpecSetPlanGoalsItemDetail)),
							"subgoals": map[string]any{
								"type":        "array",
								"description": d(prompts.ToolSpecSetPlanGoalsItemSubgoals),
								"items": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"title":  api.StringProperty(d(prompts.ToolSpecSetPlanGoalsItemSubgoalsItemTitle)),
										"detail": api.StringProperty(d(prompts.ToolSpecSetPlanGoalsItemSubgoalsItemDetail)),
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
	}
}

func declareGetPlan(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecGetPlan),
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
	}
}

func declareUpdatePlanStatus(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecUpdatePlanStatus),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":     api.StringProperty(d(prompts.ToolSpecUpdatePlanStatusID)),
				"status": api.StringProperty("pending|in_progress|done"),
			},
			"required": []string{"id", "status"},
		},
	}
}
