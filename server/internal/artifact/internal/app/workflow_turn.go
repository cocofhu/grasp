package app

import (
	"context"

	"github.com/cocofhu/grasp/internal/artifact/api"
)

// WorkflowRevisions looks up provenance from both sides of the versioning
// transition in one read. A later writer cannot steal an earlier receipt.
func (s *ArtifactService) WorkflowRevisions(ctx context.Context, runID, turnID string) ([]api.WorkflowRevision, error) {
	var rows []api.WorkflowRevision
	err := s.db.For(ctx).Raw(`
		SELECT id AS artifact_id, name, revision FROM artifacts
		WHERE run_id = ? AND workflow_turn_id = ?
		UNION ALL
		SELECT v.artifact_id, a.name, v.revision FROM artifact_versions v
		JOIN artifacts a ON a.id = v.artifact_id
		WHERE v.run_id = ? AND v.workflow_turn_id = ?
		ORDER BY artifact_id, revision
	`, runID, turnID, runID, turnID).Scan(&rows).Error
	return rows, err
}
