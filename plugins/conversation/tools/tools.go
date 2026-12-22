// Package tools binds the MCP actions and descriptions owned by the conversation plugin.
package tools

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/plugins/mcp/api"
)

type Host interface {
	ToolAskQuestion(string, string, map[string]any) (string, bool)
	ToolAskForm(string, string, map[string]any) (string, bool)
	GetConversationHistory(string, string, map[string]any) (string, bool)
}
type actions struct {
	AskQuestion api.Handler
	AskForm     api.Handler
	GetHistory  api.Handler
}

func Bind(host Host) []api.Tool {
	return declarations(actions{
		AskQuestion: api.Bind(host.ToolAskQuestion),
		AskForm:     api.Bind(host.ToolAskForm),
		GetHistory:  api.Bind(host.GetConversationHistory),
	})
}

func declarations(actions actions) []api.Tool {
	return []api.Tool{
		{Name: "ask_question", Group: api.Base, Call: actions.AskQuestion, Metadata: declareAskQuestion},
		{Name: "ask_form", Group: api.Base, Call: actions.AskForm, Metadata: declareAskForm},
		{Name: "get_history", OmitBody: "conversation", Group: api.Conversation, Call: actions.GetHistory, Metadata: declareGetHistory},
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

func declareGetHistory(l lang.Tag) map[string]any {
	return map[string]any{

		"description": prompts.Text(l, prompts.ToolGetHistoryDescription, nil),
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"view":   map[string]any{"type": "string", "enum": []string{"summary", "messages"}, "default": "summary"},
				"cursor": map[string]any{"type": "string", "description": prompts.Text(l, prompts.ToolGetHistoryCursor, nil)},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
			},
		},
	}
}
