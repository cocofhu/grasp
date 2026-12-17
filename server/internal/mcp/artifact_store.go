package mcp

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact/api"
)

type mcpStore struct {
	service api.Service
}

// WorkflowStore also reports read failures for inputs to workflow verdicts.
type WorkflowStore interface {
	Store
	LookupContent(context.Context, string, string) (string, bool, error)
}

func (s mcpStore) LookupContent(ctx context.Context, runID, name string) (string, bool, error) {
	return s.service.LookupContent(ctx, runID, name)
}

// NewArtifactStore adapts the artifact service to MCP storage calls.
func NewArtifactStore(service api.Service) WorkflowStore {
	return mcpStore{service: service}
}

var (
	_ Store           = mcpStore{}
	_ StampStore      = mcpStore{}
	_ ArtifactDeleter = mcpStore{}
)

func (s mcpStore) Save(runID, nodeID, name, kind, content string) (string, error) {
	return s.service.Save(context.Background(), runID, nodeID, name, kind, content)
}

func (s mcpStore) Get(runID, name string) (string, bool) {
	return s.service.Get(context.Background(), runID, name)
}

func (s mcpStore) List(runID string) []ArtifactInfo {
	items := s.service.List(context.Background(), runID)
	out := make([]ArtifactInfo, len(items))
	copy(out, items)
	return out
}

func (s mcpStore) Stamps(runID string) []ArtifactStamp {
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
