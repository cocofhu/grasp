package mcp

import (
	"encoding/json"
	"fmt"
)

// toolUploadImageArtifact stores an image the agent uploaded as an artifact.
func (h *Host) ToolUploadImageArtifact(sessionID, token string, args map[string]any) (string, bool) {
	aname := asString(args["name"])
	content := asString(args["content"])
	if aname == "" {
		return "error: 'name' is required", true
	}
	id, err := h.UploadImageArtifact(sessionID, token, aname, content)
	if err != nil {
		return "upload_image_artifact failed: " + h.message(sessionID, err), true
	}
	return fmt.Sprintf("ok: uploaded image artifact %q (id=%s)", aname, id), false
}

// toolWriteArtifact writes a text artifact.
func (h *Host) ToolWriteArtifact(sessionID, token string, args map[string]any) (string, bool) {
	aname := asString(args["name"])
	content := asString(args["content"])
	kind := asString(args["kind"])
	if aname == "" {
		return "error: 'name' is required", true
	}
	id, err := h.WriteArtifact(sessionID, token, aname, content, kind)
	if err != nil {
		return "write_artifact failed: " + h.message(sessionID, err), true
	}
	return fmt.Sprintf("ok: wrote artifact %q (id=%s)", aname, id), false
}

// toolReadArtifact returns an artifact the active Agent may read.
func (h *Host) ToolReadArtifact(sessionID, token string, args map[string]any) (string, bool) {
	content, err := h.ReadArtifact(sessionID, token, asString(args["name"]))
	if err != nil {
		return "read_artifact failed: " + h.message(sessionID, err), true
	}
	return content, false
}

// toolListArtifacts lists the session's artifacts the active Agent may read.
func (h *Host) ToolListArtifacts(sessionID, token string, args map[string]any) (string, bool) {
	infos, err := h.ListArtifacts(sessionID, token)
	if err != nil {
		return "list_artifacts failed: " + h.message(sessionID, err), true
	}
	b, _ := json.Marshal(infos)
	return string(b), false
}
