package tools

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

type manifest struct {
	toolregistry.ArtifactRef
	Name   string `json:"name"`
	Size   int    `json:"sizeBytes"`
	SHA256 string `json:"sha256"`
}

// The same invocation resolves the manifest and serves the optional stream.
// The Runner cannot choose another session or override an attached revision.
func (a Inputs) getArtifact(ctx context.Context, c toolapi.Invocation) (string, bool) {
	const unavailable = "get_artifact failed: artifact storage unavailable"
	if a.Store == nil || c.SessionID == "" {
		return unavailable, true
	}
	ref, err := a.authorize(ctx, c)
	if err != nil {
		if errors.Is(err, toolregistry.ErrArtifactNotFound) {
			return "get_artifact failed: artifact not found or not readable in this chat", true
		}
		return unavailable, true
	}
	item, err := a.Store.DescribeFile(ctx, ref)
	if errors.Is(err, toolregistry.ErrArtifactNotFound) {
		return "get_artifact failed: revision not found", true
	}
	if err != nil || item.ID != ref.ID || item.Revision != ref.Revision || item.SizeBytes < 0 || len(item.SHA256) != 64 || ctx.Err() != nil {
		return unavailable, true
	}
	if _, err := hex.DecodeString(item.SHA256); err != nil {
		return unavailable, true
	}
	if c.Download != nil {
		file, err := a.Store.OpenFile(ctx, ref)
		if err != nil {
			return unavailable, true
		}
		defer func() { _ = file.Reader.Close() }()
		if file.Artifact.ID != ref.ID || file.Artifact.Revision != ref.Revision || ctx.Err() != nil || c.Download(file.Reader, int64(item.SizeBytes)) != nil {
			return unavailable, true
		}
	}
	data, err := json.Marshal(manifest{ref, item.Name, item.SizeBytes, item.SHA256})
	if err != nil {
		return unavailable, true
	}
	return string(data), false
}

func (a Inputs) authorize(ctx context.Context, c toolapi.Invocation) (toolregistry.ArtifactRef, error) {
	var empty toolregistry.ArtifactRef
	if raw, ok := c.Arguments["ref"]; ok {
		id, ok := raw.(string)
		if !ok || len(c.Arguments) != 1 || strings.TrimSpace(id) == "" || c.Restricted || a.References == nil {
			return empty, toolregistry.ErrArtifactNotFound
		}
		ref, err := a.References.AttachedFile(ctx, c.SessionID, id)
		if err != nil || ref.ID == "" || ref.Revision <= 0 {
			return empty, toolregistry.ErrArtifactNotFound
		}
		return ref, a.Store.CanGetArtifact(ctx, c.SessionID, ref, true)
	}
	in, valid := decodeArtifact(c.Arguments, false)
	if !valid || in.rev <= 0 {
		return empty, toolregistry.ErrArtifactNotFound
	}
	ref := toolregistry.ArtifactRef{ID: in.id, Revision: in.rev}
	if c.Restricted {
		owner, found, err := a.Store.ArtifactSession(ctx, ref.ID)
		if err != nil || !found || owner != c.SessionID {
			return empty, toolregistry.ErrArtifactNotFound
		}
	}
	return ref, a.Store.CanGetArtifact(ctx, c.SessionID, ref, false)
}
