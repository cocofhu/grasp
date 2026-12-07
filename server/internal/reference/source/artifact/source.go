package artifact

import (
	"context"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/reference/api"
)

func New(actions api.Actions) api.Entry {
	actions.DisplayReference = display
	return api.Entry{Lane: conversationwire.ArtifactLane, Source: actions, Key: api.ScopedKey}
}

func display(_ context.Context, req api.DisplayRequest) api.Display {
	ref := req.Reference
	data := prompts.Args{"ID": ref.ID, "Title": ref.Title}
	var text string
	switch ref.Error {
	case models.ReferenceErrorDeleted:
		text = prompts.Text(req.Language, prompts.ReferenceArtifactDeleted, data)
	case "":
		data["Revision"] = ref.Anchor
		data["Tool"] = fmt.Sprintf("grasp-tool.read_reference(ref=%q)", ref.ID)
		text = prompts.Text(req.Language, prompts.ReferenceArtifactEntry, data)
	default:
		text = prompts.Text(req.Language, prompts.ReferenceArtifactUnavailable, data)
	}
	if req.Index {
		text = strings.TrimSpace(text)
	}
	return api.Display{Text: text}
}
