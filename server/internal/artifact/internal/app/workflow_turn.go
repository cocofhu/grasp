package app

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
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

// ReadWorkflowRevision distinguishes a missing product from a failed read.
// A storage error must leave the original receipt available for settlement.
func (s *ArtifactService) ReadWorkflowRevision(ctx context.Context, runID string, ref api.WorkflowRevision) (string, bool, error) {
	db := s.db.For(ctx)
	var live models.Artifact
	err := db.First(&live, "id = ?", ref.ArtifactID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if live.RunID != runID || live.Name != ref.Name || !visibleArtifactName(live.Name) {
		return "", false, nil
	}
	if live.Revision == ref.Revision {
		return live.Content, true, nil
	}
	var version models.ArtifactVersion
	err = db.Where("artifact_id = ? AND revision = ? AND run_id = ?", ref.ArtifactID, ref.Revision, runID).First(&version).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return version.Content, true, nil
}
