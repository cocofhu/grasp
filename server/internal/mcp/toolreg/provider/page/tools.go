// Package page binds the page MCP tools.
package page

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Actions supplies each tool’s existing operation.
type Actions struct {
	PageState  api.Handler
	PageClick  api.Handler
	PageInput  api.Handler
	PageSelect api.Handler
	PageScroll api.Handler
}

func Tools(actions Actions) []api.Tool {
	return []api.Tool{
		{Name: "page_state", Group: api.Pages, Call: actions.PageState, WorkflowOnly: true, Metadata: declarePageState},
		{Name: "page_click", Group: api.Pages, Call: actions.PageClick, WorkflowOnly: true, Metadata: declarePageClick},
		{Name: "page_input", Group: api.Pages, Call: actions.PageInput, WorkflowOnly: true, Metadata: declarePageInput},
		{Name: "page_select", Group: api.Pages, Call: actions.PageSelect, WorkflowOnly: true, Metadata: declarePageSelect},
		{Name: "page_scroll", Group: api.Pages, Call: actions.PageScroll, WorkflowOnly: true, Metadata: declarePageScroll},
	}
}

func declarePageState(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return withSession(l, map[string]any{

		"description": d(prompts.ToolSpecPageState),
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
	})
}

func declarePageClick(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	idx := map[string]any{"type": "integer", "description": d(prompts.ToolSpecPageElementIndex)}
	sid := api.StringProperty(d(prompts.ToolSpecPageStateID))
	return withSession(l, map[string]any{

		"description": d(prompts.ToolSpecPageClick),
		"inputSchema": map[string]any{
			"type":       "object",
			"properties": map[string]any{"index": idx, "state_id": sid},
			"required":   []string{"index", "state_id"},
		},
	})
}

func declarePageInput(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	idx := map[string]any{"type": "integer", "description": d(prompts.ToolSpecPageElementIndex)}
	sid := api.StringProperty(d(prompts.ToolSpecPageStateID))
	return withSession(l, map[string]any{

		"description": d(prompts.ToolSpecPageInput),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"index": idx, "state_id": sid,
				"text": api.StringProperty(d(prompts.ToolSpecPageInputText)),
			},
			"required": []string{"index", "state_id", "text"},
		},
	})
}

func declarePageSelect(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	idx := map[string]any{"type": "integer", "description": d(prompts.ToolSpecPageElementIndex)}
	sid := api.StringProperty(d(prompts.ToolSpecPageStateID))
	return withSession(l, map[string]any{

		"description": d(prompts.ToolSpecPageSelect),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"index": idx, "state_id": sid,
				"option": api.StringProperty(d(prompts.ToolSpecPageSelectOption)),
			},
			"required": []string{"index", "state_id", "option"},
		},
	})
}

func declarePageScroll(l lang.Tag) map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	idx := map[string]any{"type": "integer", "description": d(prompts.ToolSpecPageElementIndex)}
	return withSession(l, map[string]any{

		"description": d(prompts.ToolSpecPageScroll),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"down":     map[string]any{"type": "boolean", "description": d(prompts.ToolSpecPageScrollDown)},
				"pages":    map[string]any{"type": "number", "description": d(prompts.ToolSpecPageScrollPages)},
				"index":    idx,
				"state_id": api.StringProperty(d(prompts.ToolSpecPageScrollStateID)),
			},
		},
	})
}

func withSession(l lang.Tag, metadata map[string]any) map[string]any {
	schema := metadata["inputSchema"].(map[string]any)
	schema["properties"].(map[string]any)["session_id"] = api.StringProperty(prompts.Text(l, prompts.ToolSpecPageSessionID, nil))
	required, _ := schema["required"].([]string)
	schema["required"] = append(required, "session_id")
	return metadata
}
