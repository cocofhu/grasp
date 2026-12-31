// Package api describes the scene exchange between the two editor transports.
package api

import (
	"context"
	"encoding/json"
)

const MaxSceneBytes = 8 << 20

type Document struct {
	Name         string          `json:"name"`
	ArtifactID   string          `json:"artifact_id,omitempty"`
	BaseRevision *int            `json:"base_revision"`
	Scene        json.RawMessage `json:"scene"`
}

type Receipt struct {
	ArtifactID string `json:"artifact_id"`
	Revision   int    `json:"revision"`
}

type Editor interface {
	Save(ctx context.Context, session, user string, doc Document) (Receipt, error)
	SaveTurn(ctx context.Context, session string, doc Document) (Receipt, error)
}
