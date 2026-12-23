// Package tools binds the MCP actions and descriptions owned by the conversation plugin.
package tools

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
)

type Host interface {
	ToolAskQuestion(string, string, map[string]any) (string, bool)
	ToolAskForm(string, string, map[string]any) (string, bool)
	GetConversationHistory(string, string, map[string]any) (string, bool)
}
type actions struct {
	AskQuestion toolapi.Handler
	AskForm     toolapi.Handler
	GetHistory  toolapi.Handler
}

func Bind(host Host) []toolapi.Tool {
	return declarations(actions{
		AskQuestion: toolapi.Bind(host.ToolAskQuestion),
		AskForm:     toolapi.Bind(host.ToolAskForm),
		GetHistory:  toolapi.Bind(host.GetConversationHistory),
	})
}

func declarations(actions actions) []toolapi.Tool {
	return []toolapi.Tool{
		{Name: "ask_question", Group: toolapi.Base, Call: actions.AskQuestion, Metadata: declareAskQuestion},
		{Name: "ask_form", Group: toolapi.Base, Call: actions.AskForm, Metadata: declareAskForm},
		{Name: "get_history", OmitBody: "conversation", Group: toolapi.Conversation, Call: actions.GetHistory, Metadata: declareGetHistory},
	}
}
func declareAskQuestion(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return map[string]any{

		"description": d(conversationmsg.ToolSpecAskQuestion),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"questions": map[string]any{
					"type":        "array",
					"description": d(conversationmsg.ToolSpecAskQuestionQuestions),
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"id":     toolapi.StringProperty(d(conversationmsg.ToolSpecAskQuestionQuestionsItemID)),
							"prompt": toolapi.StringProperty(d(conversationmsg.ToolSpecAskQuestionQuestionsItemPrompt)),
							"options": map[string]any{
								"type":        "array",
								"description": d(conversationmsg.ToolSpecAskQuestionQuestionsItemOptions),
								"items": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"id":          toolapi.StringProperty(d(conversationmsg.ToolSpecAskQuestionQuestionsItemOptionsItemID)),
										"label":       toolapi.StringProperty(d(conversationmsg.ToolSpecAskQuestionQuestionsItemOptionsItemLabel)),
										"recommended": map[string]any{"type": "boolean", "description": d(conversationmsg.ToolSpecAskQuestionQuestionsItemOptionsItemRecommended)},
										"demoHtml":    toolapi.StringProperty(d(conversationmsg.ToolSpecAskQuestionQuestionsItemOptionsItemDemoHtml)),
									},
								},
							},
							"allowMultiple": map[string]any{"type": "boolean", "description": d(conversationmsg.ToolSpecAskQuestionQuestionsItemAllowMultiple)},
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

		"description": d(conversationmsg.ToolSpecAskForm),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title": toolapi.StringProperty(d(conversationmsg.ToolSpecAskFormTitle)),
				"fields": map[string]any{
					"type":        "array",
					"description": d(conversationmsg.ToolSpecAskFormFields),
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":        toolapi.StringProperty(d(conversationmsg.ToolSpecAskFormFieldsItemName)),
							"label":       toolapi.StringProperty(d(conversationmsg.ToolSpecAskFormFieldsItemLabel)),
							"type":        toolapi.StringProperty(d(conversationmsg.ToolSpecAskFormFieldsItemType)),
							"required":    map[string]any{"type": "boolean", "description": d(conversationmsg.ToolSpecAskFormFieldsItemRequired)},
							"placeholder": toolapi.StringProperty(d(conversationmsg.ToolSpecAskFormFieldsItemPlaceholder)),
							"value":       toolapi.StringProperty(d(conversationmsg.ToolSpecAskFormFieldsItemValue)),
							"why":         toolapi.StringProperty(d(conversationmsg.ToolSpecAskFormFieldsItemWhy)),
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

		"description": prompts.Text(l, conversationmsg.ToolGetHistoryDescription, nil),
		"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		"inputSchema": map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"view":   map[string]any{"type": "string", "enum": []string{"summary", "messages"}, "default": "summary"},
				"cursor": map[string]any{"type": "string", "description": prompts.Text(l, conversationmsg.ToolGetHistoryCursor, nil)},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
			},
		},
	}
}
