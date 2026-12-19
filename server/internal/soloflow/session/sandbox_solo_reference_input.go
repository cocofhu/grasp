package session

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

func referenceScopeOf(row *soloapi.Session) refapi.Scope {
	if row == nil {
		return refapi.Scope{}
	}
	return newSoloReferenceScope(row.ID, row.UserID, row.AgentName, row.Repos)
}

// prepareReferences validates explicit picks at send time. Solo targets must
// be other sessions of the same user; GitHub targets get one access check with
// the credential the sandbox would use. The snapshot is pinned later, when the
// turn begins.
func (s *SoloService) prepareReferences(ctx context.Context, row *soloapi.Session, inputs []ReferenceInput) ([]models.MessageReference, error) {
	return s.references().Prepare(ctx, referenceScopeOf(row), inputs)
}

// pinReferences anchors Solo history when the turn begins, and preserves the
// artifact revision recorded at send time. A target deleted while queued is
// marked and the turn still runs.
func (s *SoloService) pinReferences(row *soloapi.Session, refs []models.MessageReference) []models.MessageReference {
	return s.references().Pin(context.Background(), referenceScopeOf(row), refs)
}
