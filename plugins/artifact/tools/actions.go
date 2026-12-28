package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

const (
	searchProperty = "q"
	sourceProperty = "source"
	cursorProperty = "cursor"
	limitProperty  = "limit"
)

func listQuery(c toolapi.Invocation) (toolregistry.ArtifactQuery, bool) {
	q := toolregistry.ArtifactQuery{
		Restricted:        c.Restricted,
		IncludeReferences: !c.Restricted && c.HasTool != nil && c.HasTool("read_reference"),
	}
	for key, raw := range c.Arguments {
		value, ok := raw.(string)
		switch key {
		case cursorProperty:
			q.Cursor = value
		case searchProperty:
			q.Q = value
		case sourceProperty:
			q.Source = toolregistry.ArtifactSourceFilter(value)
		case limitProperty:
			switch n := raw.(type) {
			case int:
				q.Limit = n
			case json.Number:
				limit, err := strconv.Atoi(n.String())
				if err != nil {
					return q, false
				}
				q.Limit = limit
			}
			ok = q.Limit > 0
		default:
			return q, false
		}
		if !ok {
			return q, false
		}
	}
	return q, true
}

func (a Inputs) listArtifacts(ctx context.Context, c toolapi.Invocation) (string, bool) {
	const invalid = "list_artifacts requires optional q, source, cursor and a limit from 1 to 100"
	if a.Store == nil || c.SessionID == "" {
		return "list_artifacts failed: " + toolregistry.ErrArtifactNotFound.Error(), true
	}
	query, ok := listQuery(c)
	if !ok {
		return invalid, true
	}
	rows, next, err := a.Store.ReadablePage(ctx, c.SessionID, query)
	if errors.Is(err, toolregistry.ErrInvalidArtifactQuery) {
		return invalid, true
	}
	if err != nil {
		return "list_artifacts failed: artifact storage unavailable", true
	}
	items := make([]toolregistry.ArtifactInfo, len(rows))
	for i, row := range rows {
		items[i] = row.Info()
	}
	data, err := json.Marshal(struct {
		Items []toolregistry.ArtifactInfo `json:"items"`
		Next  string                      `json:"nextCursor,omitempty"`
	}{items, next})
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
