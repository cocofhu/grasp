package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// ArtifactFiles delivers products for a server-selected sandbox and turn.
type ArtifactFiles interface {
	Import(context.Context, string, string, string, string) (models.ArtifactAttachment, error)
	SendFile(context.Context, string, string, string, string, string) (models.ArtifactAttachment, error)
	SendExisting(context.Context, string, string, string, int, string) (models.ArtifactAttachment, error)
}

func (h *Host) SetArtifactFiles(files ArtifactFiles) {
	h.mu.Lock()
	h.artifactFiles = files
	h.mu.Unlock()
}

func isFileTool(name string) bool {
	return name == string(toolNameSendFile) || name == string(toolNameUploadFileArtifact) || name == string(toolNameSendArtifact)
}

func (h *Host) runFileTool(runID, token, name string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return ErrUnauthorized.Error(), true
	}
	h.mu.RLock()
	files := h.artifactFiles
	h.mu.RUnlock()
	if files == nil {
		return "file delivery is unavailable", true
	}
	if name == string(toolNameSendArtifact) {
		if revision, supplied := args["revision"]; supplied && asInt(revision) < 1 {
			return "revision must be positive", true
		}
		metadata, ok := h.store.(interface {
			LookupArtifactByID(string) (artifactapi.Artifact, bool)
		})
		if !ok {
			return "artifact metadata is unavailable", true
		}
		a, ok := metadata.LookupArtifactByID(asString(args["artifact_id"]))
		if !ok || a.RunID != runID || !h.readAllowed(runID, token, a.Name) {
			return "artifact not found or not readable in current scope", true
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	nodeID := h.ActiveNode(runID)
	var attachment models.ArtifactAttachment
	var err error
	switch name {
	case string(toolNameUploadFileArtifact):
		attachment, err = files.Import(ctx, runID, nodeID, asString(args["path"]), asString(args["name"]))
	case string(toolNameSendFile):
		attachment, err = files.SendFile(ctx, runID, nodeID, asString(args["path"]), asString(args["name"]), asString(args["caption"]))
	case string(toolNameSendArtifact):
		attachment, err = files.SendExisting(ctx, runID, nodeID, asString(args["artifact_id"]), asInt(args["revision"]), asString(args["caption"]))
	default:
		err = errors.New("unknown file tool")
	}
	if err != nil {
		return name + " failed: " + h.message(runID, err), true
	}
	encoded, _ := json.Marshal(attachment)
	return string(encoded), false
}

func fileTools(l lang.Tag) []map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	tool := func(name, desc string, props map[string]any, required ...string) map[string]any {
		return map[string]any{"name": name, "description": desc, "inputSchema": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
	}
	return []map[string]any{
		tool("send_file", d(prompts.ToolSpecSendFile), map[string]any{"path": str(d(prompts.ToolSpecSendFilePath)), "name": str(d(prompts.ToolSpecSendFileName)), "caption": str(d(prompts.ToolSpecSendFileCaption))}, "path"),
		tool("upload_file_artifact", d(prompts.ToolSpecUploadFileArtifact), map[string]any{"path": str(d(prompts.ToolSpecUploadFileArtifactPath)), "name": str(d(prompts.ToolSpecUploadFileArtifactName))}, "path"),
		tool("send_artifact", d(prompts.ToolSpecSendArtifact), map[string]any{"artifact_id": str(d(prompts.ToolSpecSendArtifactArtifactID)), "revision": map[string]any{"type": "integer", "minimum": 1, "description": d(prompts.ToolSpecSendArtifactRevision)}, "caption": str(d(prompts.ToolSpecSendArtifactCaption))}, "artifact_id"),
	}
}
