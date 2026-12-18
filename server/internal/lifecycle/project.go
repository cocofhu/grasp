package lifecycle

import (
	"context"

	"github.com/cocofhu/grasp/internal/database"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"gorm.io/gorm"
)

type ProjectRemoval struct {
	db       database.Handle
	projects projectapi.RowDeletion
}

func NewProjectRemoval(db *gorm.DB, projects projectapi.RowDeletion) *ProjectRemoval {
	return &ProjectRemoval{db: database.NewHandle(db), projects: projects}
}

func (r *ProjectRemoval) RemoveProject(ctx context.Context, projectID string) error {
	return r.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		return r.projects.DeleteProject(txCtx, projectID)
	})
}
