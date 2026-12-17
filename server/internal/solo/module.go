// Package solo assembles storage for Solo sessions and their saved transcripts.
package solo

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
	"github.com/cocofhu/grasp/internal/solo/internal/store"
	"gorm.io/gorm"
)

// Records holds the Solo session and message operations used by the application.
type Records = store.Records

// Storage inputs keep the existing turn fields used by the Solo application.
type (
	UserTurn    = store.UserTurn
	TurnResult  = store.TurnResult
	Compaction  = store.Compaction
	Instruction = store.Instruction
)

// Native outcomes that can be resolved by the Solo worker without a frame.
const (
	CompactUnsupported = store.CompactUnsupported
	CompactFailed      = store.CompactFailed
	CompactCancelled   = store.CompactCancelled
	CompactUnknown     = store.CompactUnknown
)

func NewRecords(db *gorm.DB) *Records { return store.NewRecords(db) }

// ProjectInstructions selects the user instruction fields for history assembly.
func ProjectInstructions(rows []models.SoloMessage) []Instruction {
	return store.ProjectInstructions(rows)
}

// ReferenceIndex exposes the records' reference queries through the Solo API.
func ReferenceIndex(records *Records) api.ReferenceIndex { return referenceIndex{records} }

type referenceIndex struct{ records *Records }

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

func (r referenceIndex) ReferenceTarget(_ context.Context, userID, id string) (api.ReferenceTarget, error) {
	return r.records.ReadReferenceTarget(userID, id)
}

func (r referenceIndex) PinnedReferenceAnchor(_ context.Context, sessionID string) (string, int, error) {
	return r.records.ReadPinnedReferenceAnchor(sessionID)
}
