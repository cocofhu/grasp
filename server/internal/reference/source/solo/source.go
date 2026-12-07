package solo

import (
	"context"
	"fmt"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/reference/api"
)

func New(actions api.Actions) api.Entry {
	displayBlock := actions.DisplayReference
	actions.DisplayReference = func(ctx context.Context, req api.DisplayRequest) api.Display {
		if !req.Index {
			return displayBlock(ctx, req)
		}
		ref := req.Reference
		tool := fmt.Sprintf("grasp-tool.read_reference(ref=%q)", ref.ID)
		return api.Display{Text: prompts.Text(req.Language, prompts.ReferenceIndexSession,
			prompts.Args{"ID": ref.ID, "Title": ref.Title, "Tool": tool})}
	}
	return api.Entry{Lane: conversationwire.SoloLane, Source: actions, Key: api.ScopedKey}
}
