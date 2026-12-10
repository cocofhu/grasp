// Package artifactstore adapts the artifact service to MCP operations.
package artifactstore

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact/api"
)

type Records interface {
	LookupArtifact(runID, name string) (api.Artifact, bool)
}

type Store struct {
	Service api.Service
}

func (s Store) Save(runID, nodeID, name, kind, content string) (string, error) {
	return s.Service.Save(context.Background(), runID, nodeID, name, kind, content)
}

func (s Store) Get(runID, name string) (string, bool) {
	return s.Service.Get(context.Background(), runID, name)
}

func (s Store) List(runID string) []api.Info {
	items := s.Service.List(context.Background(), runID)
	out := make([]api.Info, len(items))
	copy(out, items)
	return out
}

func (s Store) Stamps(runID string) []api.Stamp {
	return s.Service.Stamps(context.Background(), runID)
}

func (s Store) Delete(runID, name string) error {
	return s.Service.Delete(context.Background(), runID, name)
}

func (s Store) LookupArtifact(runID, name string) (api.Artifact, bool) {
	return s.Service.GetRecord(context.Background(), runID, name)
}

func (s Store) LookupArtifactByID(id string) (api.Artifact, bool) {
	return s.Service.GetByID(context.Background(), id)
}
