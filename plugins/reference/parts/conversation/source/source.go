package source

import (
	"context"
	"fmt"

	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/plugins/reference/api"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

func New(actions api.Actions) api.Entry {
	displayBlock := actions.DisplayReference
	actions.DisplayReference = func(ctx context.Context, req api.DisplayRequest) api.Display {
		if !req.Index {
			return displayBlock(ctx, req)
		}
		ref := req.Reference
		tool := fmt.Sprintf("grasp-tool.read_reference(ref=%q)", ref.ID)
		return api.Display{Text: prompts.Text(req.Language, referencemsg.ReferenceIndexSession, prompts.Args{"ID": ref.ID, "Title": ref.Title, "Tool": tool})}
	}
	return api.Entry{Lane: api.LaneConversation, Source: actions, Key: api.ScopedKey}
}
