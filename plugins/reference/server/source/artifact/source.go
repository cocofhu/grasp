package artifact

import (
	"context"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/reference/api"
)

func New(actions api.Actions) api.Entry {
	actions.DisplayReference = display
	return api.Entry{Lane: api.ArtifactLane, Source: actions, Key: api.ScopedKey}
}

func display(_ context.Context, req api.DisplayRequest) api.Display {
	ref := req.Reference
	data := map[string]any{"ID": ref.ID, "Title": ref.Title}
	var text string
	switch ref.Error {
	case api.ArtifactDeleted:
		text = req.ArtifactDeletedText(data)
	case "":
		data["Revision"] = ref.Anchor
		data["Tool"] = fmt.Sprintf("grasp-tool.read_reference(ref=%q)", ref.ID)
		text = req.ArtifactEntryText(data)
	default:
		text = req.ArtifactUnavailableText(data)
	}
	if req.Index {
		text = strings.TrimSpace(text)
	}
	return api.Display{Text: text}
}
