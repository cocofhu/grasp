package mcp

import (
	"errors"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/mcp/internal/artifactstore"
)

// ResolveRunArtifactDownload checks a live token and the same read scope as
// read_artifact before revealing an artifact ID.
func (h *Host) ResolveRunArtifactDownload(runID, token, name string) (api.Artifact, error) {
	if !h.authorize(runID, token) {
		return api.Artifact{}, ErrUnauthorized
	}
	if store, ok := h.store.(artifactstore.Records); ok && !IsFeedbackArtifactName(name) && h.readAllowed(runID, token, name) {
		if artifact, found := store.LookupArtifact(runID, name); found {
			return artifact, nil
		}
	}
	return api.Artifact{}, errors.New("mcp: artifact not found")
}

func (h *Host) artifactDownload(runID string, artifact api.Artifact) string {
	if store, ok := h.store.(artifactstore.Downloads); ok {
		return store.ArtifactDownload(runID, artifact)
	}
	return ""
}
