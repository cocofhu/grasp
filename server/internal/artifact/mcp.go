package artifact

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/mcp"
)

type mcpStore struct {
	service api.Service
}

var (
	_ mcp.Store           = mcpStore{}
	_ mcp.StampStore      = mcpStore{}
	_ mcp.ArtifactDeleter = mcpStore{}
)

func (s mcpStore) Save(runID, nodeID, name, kind, content string) (string, error) {
	return s.service.Save(context.Background(), runID, nodeID, name, kind, content)
}

func (s mcpStore) Get(runID, name string) (string, bool) {
	return s.service.Get(context.Background(), runID, name)
}

func (s mcpStore) List(runID string) []mcp.ArtifactInfo {
	items := s.service.List(context.Background(), runID)
	out := make([]mcp.ArtifactInfo, len(items))
	for i, item := range items {
		out[i] = mcp.ArtifactInfo(item)
	}
	return out
}

func (s mcpStore) Stamps(runID string) []mcp.ArtifactStamp {
	return s.service.Stamps(context.Background(), runID)
}

func (s mcpStore) Delete(runID, name string) error {
	return s.service.Delete(context.Background(), runID, name)
}

func (s mcpStore) LookupArtifact(runID, name string) (api.Artifact, bool) {
	return s.service.GetRecord(context.Background(), runID, name)
}

func (s mcpStore) LookupArtifactByID(id string) (api.Artifact, bool) {
	return s.service.GetByID(context.Background(), id)
}
