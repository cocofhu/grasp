// Package interaction binds the interaction MCP tools.
package interaction

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Actions supplies each tool’s existing operation.
type Actions struct {
	AskQuestion api.Handler
	AskForm     api.Handler
}

func Tools(actions Actions) []api.Tool {
	return []api.Tool{
		{Name: "ask_question", Group: api.Base, Call: actions.AskQuestion, Metadata: declareAskQuestion},
		{Name: "ask_form", Group: api.Base, Call: actions.AskForm, Metadata: declareAskForm},
	}
}

func declareAskQuestion(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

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
							"id":     api.StringProperty(d(prompts.ToolSpecAskQuestionQuestionsItemID)),
							"prompt": api.StringProperty(d(prompts.ToolSpecAskQuestionQuestionsItemPrompt)),
							"options": map[string]any{
								"type":        "array",
								"description": d(prompts.ToolSpecAskQuestionQuestionsItemOptions),
								"items": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"id":          api.StringProperty(d(prompts.ToolSpecAskQuestionQuestionsItemOptionsItemID)),
										"label":       api.StringProperty(d(prompts.ToolSpecAskQuestionQuestionsItemOptionsItemLabel)),
										"recommended": map[string]any{"type": "boolean", "description": d(prompts.ToolSpecAskQuestionQuestionsItemOptionsItemRecommended)},
										"demoHtml":    api.StringProperty(d(prompts.ToolSpecAskQuestionQuestionsItemOptionsItemDemoHtml)),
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
	}
}

func declareAskForm(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(prompts.ToolSpecAskForm),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title": api.StringProperty(d(prompts.ToolSpecAskFormTitle)),
				"fields": map[string]any{
					"type":        "array",
					"description": d(prompts.ToolSpecAskFormFields),
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":        api.StringProperty(d(prompts.ToolSpecAskFormFieldsItemName)),
							"label":       api.StringProperty(d(prompts.ToolSpecAskFormFieldsItemLabel)),
							"type":        api.StringProperty(d(prompts.ToolSpecAskFormFieldsItemType)),
							"required":    map[string]any{"type": "boolean", "description": d(prompts.ToolSpecAskFormFieldsItemRequired)},
							"placeholder": api.StringProperty(d(prompts.ToolSpecAskFormFieldsItemPlaceholder)),
							"value":       api.StringProperty(d(prompts.ToolSpecAskFormFieldsItemValue)),
							"why":         api.StringProperty(d(prompts.ToolSpecAskFormFieldsItemWhy)),
						},
						"required": []string{"name", "label"},
					},
				},
			},
			"required": []string{"fields"},
		},
	}
}
