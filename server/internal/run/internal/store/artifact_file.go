package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ArtifactFileOwner struct{ db database.Handle }

func NewArtifactFileOwner(db *gorm.DB) *ArtifactFileOwner {
	return &ArtifactFileOwner{db: database.NewHandle(db)}
}

func (s *ArtifactFileOwner) LockFileNamespace(ctx context.Context, runID string) (bool, error) {
	var row struct{ ID string }
	err := s.db.For(ctx).Table("runs").Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", runID).Find(&row).Error
	return row.ID != "", err
}

func (s *ArtifactFileOwner) ReadFileWorkflow(ctx context.Context, runID string) (string, string, error) {
	var row models.Run
	err := s.db.For(ctx).Select("workflow_id", "workflow_name").Where("id = ?", runID).Find(&row).Error
	return row.WorkflowID, row.WorkflowName, err
}
