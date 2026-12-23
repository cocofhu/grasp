// Package tools contributes the explicitly grantable catalog query.
package tools

import (
	"context"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

type Inputs struct {
	Search func(context.Context, string) (string, error) `cap:"knowledge.search"`
}

func Bind(in Inputs) []toolapi.Tool {
	return []toolapi.Tool{{
		Name: "search_knowledge", Group: toolapi.Conversation, OmitBody: "knowledge",
		Metadata: func(i18n.Tag) map[string]any {
			return map[string]any{"description": "Find an exact title", "inputSchema": map[string]any{
				"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}, "required": []string{"q"},
			}}
		},
		Call: func(ctx context.Context, call toolapi.Invocation) (string, bool) {
			q, _ := call.Arguments["q"].(string)
			out, err := in.Search(ctx, q)
			if err != nil {
				return "search unavailable", true
			}
			return out, false
		},
	}}
}
