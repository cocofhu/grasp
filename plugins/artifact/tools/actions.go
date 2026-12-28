package tools

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

func (a Inputs) listArtifacts(ctx context.Context, c toolapi.Invocation) (string, bool) {
	if a.Store == nil {
		return "list_artifacts failed: " + toolregistry.ErrArtifactNotFound.Error(), true
	}
	items, err := a.Store.List(ctx, c.SessionID)
	if err != nil {
		return "list_artifacts failed: artifact storage unavailable", true
	}
	// A reference permits an exact read through the user's attachment.
	// Only a direct share adds a foreign file to the tool's catalog.
	visible := items[:0:0]
	for _, item := range items {
		local := !item.Shared && !item.Referenced
		if local || item.Shared && !c.Restricted {
			visible = append(visible, item)
		}
	}
	data, err := json.Marshal(visible)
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

const (
	targetProperty = "target_session_id"
	revokeProperty = "revoke"
)

func (a Inputs) shareArtifact(ctx context.Context, c toolapi.Invocation) (string, bool) {
	if c.Restricted || a.Store == nil {
		return "share_artifact is unavailable", true
	}
	args := c.Arguments
	target, ok := args[targetProperty].(string)
	revoke, hasRevoke := args[revokeProperty].(bool)
	in, valid := decodeArtifact(map[string]any{artifactIDProperty: args[artifactIDProperty], revisionProperty: args[revisionProperty]}, false)
	if !ok || strings.TrimSpace(target) == "" || !valid || in.rev == 0 || !(len(args) == 3 || len(args) == 4 && hasRevoke) {
		return "share_artifact requires artifact_id, positive integer revision, target_session_id and optional boolean revoke", true
	}
	ref := toolregistry.ArtifactRef{ID: in.id, Revision: in.rev}
	if err := a.Store.ShareArtifact(ctx, c.SessionID, c.Token, target, ref, revoke); err != nil {
		return "share_artifact failed: check the creating Chat, version and target conversation", true
	}
	body, err := json.Marshal(struct {
		toolregistry.ArtifactRef
		Target string `json:"targetSessionId"`
		Shared bool   `json:"shared"`
	}{ref, target, !revoke})
	return string(body), err != nil
}
