package lifecycle

import (
	"context"

	"github.com/cocofhu/grasp/internal/database"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"gorm.io/gorm"
)

type ProjectRemoval struct {
	db        database.Handle
	projects  projectapi.RowDeletion
	workflows workflowapi.ProjectDefaultsCleaner
}

func NewProjectRemoval(db *gorm.DB, projects projectapi.RowDeletion, workflows workflowapi.ProjectDefaultsCleaner) *ProjectRemoval {
	return &ProjectRemoval{db: database.NewHandle(db), projects: projects, workflows: workflows}
}

func (r *ProjectRemoval) RemoveProject(ctx context.Context, projectID string) error {
	return r.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		if err := r.workflows.ClearProjectDefaults(txCtx, projectID); err != nil {
			return err
		}
		return r.projects.DeleteProject(txCtx, projectID)
	})
}
