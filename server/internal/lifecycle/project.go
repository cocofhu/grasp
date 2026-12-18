package lifecycle

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/database"
	folderapi "github.com/cocofhu/grasp/internal/folders/api"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
)

// ProjectLifecycle serializes catalog deletion with new workspace references.
type ProjectLifecycle struct {
	db       database.Handle
	projects projectapi.Rows
	folders  folderapi.ProjectReferences
}

func NewProjectLifecycle(db *gorm.DB, projects projectapi.Rows, folders folderapi.ProjectReferences) *ProjectLifecycle {
	return &ProjectLifecycle{db: database.NewHandle(db), projects: projects, folders: folders}
}

func (r *ProjectLifecycle) RemoveProject(ctx context.Context, projectID, user string) error {
	return r.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		if err := r.projects.LockProjects(txCtx, []string{projectID}); err != nil {
			return err
		}
		if err := r.folders.CheckProjectRemoval(txCtx, projectID, user); err != nil {
			return err
		}
		return r.projects.DeleteProject(txCtx, projectID)
	})
}

// PublishReferences prevents a concurrent removal from succeeding between the
// initial catalog snapshot and the transaction adding the references.
func (r *ProjectLifecycle) PublishReferences(ctx context.Context, ids []string, publish func(context.Context) error) error {
	return r.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		if err := r.projects.LockProjects(txCtx, ids); err != nil {
			return err
		}
		return publish(txCtx)
	})
}
