package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

func (a Inputs) readArtifact(ctx context.Context, c toolapi.Invocation) (string, bool) {
	content, err := a.read(ctx, c)
	if err != nil {
		return "read_artifact failed: " + i18n.Message(i18n.EN, err), true
	}
	return content, false
}

func (a Inputs) read(ctx context.Context, c toolapi.Invocation) (string, error) {
	if a.Store == nil {
		return "", toolregistry.ErrArtifactNotFound
	}
	name, _ := c.Arguments["name"].(string)
	if strings.TrimSpace(name) == "" {
		return "", errors.New("artifact name is required")
	}
	item, found, err := a.Store.GetRecord(ctx, c.SessionID, name)
	if err != nil {
		return "", errors.New("artifact storage unavailable")
	}
	if !found {
		return "", errors.New("mcp: artifact not found")
	}
	if file, binary := toolregistry.BinaryAttachment(item); binary {
		encoded, err := json.Marshal(file)
		return string(encoded), err
	}
	return item.Content, nil
}

func (a Inputs) listArtifacts(ctx context.Context, c toolapi.Invocation) (string, bool) {
	if a.Store == nil {
		return "list_artifacts failed: " + toolregistry.ErrArtifactNotFound.Error(), true
	}
	items, err := a.Store.List(ctx, c.SessionID)
	if err != nil {
		return "list_artifacts failed: artifact storage unavailable", true
	}
	data, err := json.Marshal(items)
	if err != nil {
		return "list_artifacts failed: " + i18n.Message(i18n.EN, err), true
	}
	return string(data), false
}

func (a Inputs) pinArtifact(ctx context.Context, c toolapi.Invocation) (string, bool) {
	in, ok := decodeArtifact(c.Arguments, false)
	if !ok {
		return "pin_artifact requires an artifact_id string and optional positive integer revision", true
	}
	if a.Store == nil {
		return "pin_artifact failed: artifact storage unavailable", true
	}
	ref := toolregistry.ArtifactRef{ID: in.id, Revision: in.rev}
	if err := a.Store.PinArtifact(ctx, c.SessionID, c.Token, ref); err != nil {
		return "pin_artifact failed: " + i18n.Message(i18n.EN, err), true
	}
	body, err := json.Marshal(ref)
	if err != nil {
		return err.Error(), true
	}
	return string(body), false
}
