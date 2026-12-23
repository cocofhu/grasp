package mcp

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

type mcpStore struct {
	service attachments.Service
}

// NewArtifactStore adapts the artifact service to MCP storage calls.
func NewArtifactStore(service attachments.Service) Store {
	return mcpStore{service: service}
}

var (
	_ Store           = mcpStore{}
	_ ArtifactDeleter = mcpStore{}
)

func (s mcpStore) Save(sessionID, name, kind, content string) (string, error) {
	return s.service.Save(context.Background(), sessionID, name, kind, content)
}

func (s mcpStore) Get(sessionID, name string) (string, bool) {
	return s.service.Get(context.Background(), sessionID, name)
}

func (s mcpStore) List(sessionID string) []ArtifactInfo {
	return s.service.List(context.Background(), sessionID)
}

func (s mcpStore) Delete(sessionID, name string) error {
	return s.service.Delete(context.Background(), sessionID, name)
}

func (s mcpStore) LookupArtifact(sessionID, name string) (attachments.Artifact, bool) {
	return s.service.GetRecord(context.Background(), sessionID, name)
}

func (s mcpStore) LookupArtifactByID(id string) (attachments.Artifact, bool) {
	return s.service.GetByID(context.Background(), id)
}
