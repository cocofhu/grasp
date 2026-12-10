package mcp

import (
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/mcp/internal/artifactstore"
)

// NewArtifactStore adapts the artifact service to MCP storage calls.
func NewArtifactStore(service api.Service) Store {
	return artifactstore.Store{Service: service}
}

var _ StampStore = artifactstore.Store{}
var _ ArtifactDeleter = artifactstore.Store{}
