package source

import (
	"context"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/plugins/reference/api"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

func New(actions api.Actions) api.Entry {
	actions.DisplayReference = display
	return api.Entry{Lane: api.LaneArtifact, Source: actions, Key: api.ScopedKey}
}

func display(_ context.Context, req api.DisplayRequest) api.Display {
	ref := req.Reference
	data := map[string]any{"ID": ref.ID, "Title": ref.Title}
	var text string
	switch ref.Error {
	case api.ErrorDeleted:
		text = prompts.Text(req.Language, referencemsg.ReferenceArtifactDeleted, prompts.Args(data))
	case "":
		data["Revision"] = ref.Anchor
		data["Tool"] = fmt.Sprintf("grasp-tool.read_reference(ref=%q)", ref.ID)
		text = prompts.Text(req.Language, referencemsg.ReferenceArtifactEntry, prompts.Args(data))
	default:
		text = prompts.Text(req.Language, referencemsg.ReferenceArtifactUnavailable, prompts.Args(data))
	}
	if req.Index {
		text = strings.TrimSpace(text)
	}
	return api.Display{Text: text}
}
