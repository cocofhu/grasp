package mcp

import (
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

func (h *Host) SetArtifactFiles(files toolregistry.ArtifactFiles) {
	h.mu.Lock()
	h.artifactFiles = files
	h.mu.Unlock()
}

// ArtifactAccess checks live session ownership before supplying the selected
// plugin with the current installation's storage and delivery bindings.
func (h *Host) ArtifactAccess(id, token string) (toolregistry.ArtifactAccess, error) {
	if !h.authorize(id, token) {
		return toolregistry.ArtifactAccess{}, ErrUnauthorized
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return toolregistry.ArtifactAccess{Store: h.store, Files: h.artifactFiles, Pin: h.artifactPreview}, nil
}
