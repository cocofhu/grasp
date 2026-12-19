package storage

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
	soloturn "github.com/cocofhu/grasp/internal/solo/api/turn"
	"github.com/cocofhu/grasp/internal/solo/internal/store"
)

// ProjectInstructions selects the user instruction fields for history assembly.
func ProjectInstructions(rows []models.SoloMessage) []soloturn.Instruction {
	return store.ProjectInstructions(rows)
}

// ReferenceIndex exposes the records' reference queries through the Solo API.
func ReferenceIndex(records Records) api.ReferenceIndex { return referenceIndex{records} }

type referenceIndex struct{ records Records }

func (r referenceIndex) ReferenceCandidates(_ context.Context, userID, skipID, term string, page int) ([]api.ReferenceCandidate, error) {
	rows, err := r.records.ReadReferenceCandidatePage(userID, skipID, term, page)
	if err != nil {
		return nil, err
	}
	out := make([]api.ReferenceCandidate, len(rows))
	for i, row := range rows {
		out[i] = api.ReferenceCandidate{ID: row.ID, Title: row.Title, Status: string(row.Status), LastActiveAt: row.LastActiveAt}
	}
	return out, nil
}

func (r referenceIndex) ReferenceTarget(ctx context.Context, userID, id string) (api.ReferenceTarget, error) {
	return r.records.ReadReferenceTarget(ctx, userID, id)
}

func (r referenceIndex) PinnedReferenceAnchor(_ context.Context, sessionID string) (string, int, error) {
	return r.records.ReadPinnedReferenceAnchor(sessionID)
}
