package source

import (
	"context"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/prompts"

	"github.com/cocofhu/grasp/plugins/reference/api"
)

func New(actions api.Actions) api.Entry {
	actions.DisplayReference = display
	return api.Entry{Lane: conversationwire.ArtifactLane, Source: actions, Key: api.ScopedKey}
}

func display(_ context.Context, req conversationwire.ReferenceDisplayRequest) conversationwire.ReferenceDisplay {
	ref := req.Reference
	data := map[string]any{"ID": ref.ID, "Title": ref.Title}
	var text string
	switch ref.Error {
	case conversationwire.ReferenceErrorDeleted:
		text = prompts.Text(req.Language, prompts.ReferenceArtifactDeleted, prompts.Args(data))
	case "":
		data["Revision"] = ref.Anchor
		data["Tool"] = fmt.Sprintf("grasp-tool.read_reference(ref=%q)", ref.ID)
		text = prompts.Text(req.Language, prompts.ReferenceArtifactEntry, prompts.Args(data))
	default:
		text = prompts.Text(req.Language, prompts.ReferenceArtifactUnavailable, prompts.Args(data))
	}
	if req.Index {
		text = strings.TrimSpace(text)
	}
	return conversationwire.ReferenceDisplay{Text: text}
}
