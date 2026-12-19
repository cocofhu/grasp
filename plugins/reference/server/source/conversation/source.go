package conversation

import (
	"context"
	"fmt"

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
		return api.Display{Text: req.SessionIndexText(map[string]any{"ID": ref.ID, "Title": ref.Title, "Tool": tool})}
	}
	return api.Entry{Lane: api.ConversationLane, Source: actions, Key: api.ScopedKey}
}
