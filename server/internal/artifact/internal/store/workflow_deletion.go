package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type WorkflowArtifactDeletion struct{ db database.Handle }

func NewWorkflowArtifactDeletion(db *gorm.DB) *WorkflowArtifactDeletion {
	return &WorkflowArtifactDeletion{db: database.NewHandle(db)}
}

func (d *WorkflowArtifactDeletion) DeleteWorkflowArtifacts(ctx context.Context, runIDs []string) error {
	return d.db.For(ctx).Where("run_id IN ?", runIDs).Delete(&models.Artifact{}).Error
}
