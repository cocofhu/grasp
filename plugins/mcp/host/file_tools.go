package mcp

import (
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

func (h *Host) SetArtifactDelivery(files toolregistry.ArtifactFiles, turn toolregistry.ArtifactTurn) {
	h.mu.Lock()
	h.artifactFiles, h.artifactTurn = files, turn
	h.mu.Unlock()
}

// ArtifactAccess checks live session ownership before supplying the selected
// plugin with the current installation's storage and delivery bindings.
func (h *Host) ArtifactAccess(id, token string) (toolregistry.ArtifactAccess, error) {
	scope := h.resolveScope(id)
	if scope.check(token) != "" {
		return toolregistry.ArtifactAccess{}, ErrUnauthorized
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if scope.restricted {
		return toolregistry.ArtifactAccess{Store: h.store}, nil
	}
	return toolregistry.ArtifactAccess{Store: h.store, Files: h.artifactFiles, Pin: h.artifactPreview, CurrentTurn: h.artifactTurn}, nil
}
