package storage

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
)

// ReferenceIndex is constructed only by the optional conversation source.
// Its candidate and anchor queries stay out of the general Records interface.
func ReferenceIndex(db *gorm.DB) api.ReferenceIndex { return referenceIndex{store.NewRecords(db)} }

type referenceIndex struct{ records *store.Records }

func (r referenceIndex) ReferenceCandidates(ctx context.Context, userID, skipID, term string, page int) ([]api.ReferenceCandidate, error) {
	rows, err := r.records.ReadReferenceCandidatePage(ctx, userID, skipID, term, page)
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

func (r referenceIndex) PinnedReferenceAnchor(ctx context.Context, sessionID string) (string, int, error) {
	return r.records.ReadPinnedReferenceAnchor(ctx, sessionID)
}
