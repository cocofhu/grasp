package lifecycle

import (
	"context"

	"gorm.io/gorm"

	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// RepositoryLifecycle serializes catalog deletion with new workspace references.
type RepositoryLifecycle struct {
	db           database.Handle
	repositories repositoryapi.Rows
	projects     projectapi.RepositoryReferences
}

func NewRepositoryLifecycle(db *gorm.DB, repositories repositoryapi.Rows, projects projectapi.RepositoryReferences) *RepositoryLifecycle {
	return &RepositoryLifecycle{db: database.NewHandle(db), repositories: repositories, projects: projects}
}

func (r *RepositoryLifecycle) RemoveRepository(ctx context.Context, repositoryID, user string) error {
	return r.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		if err := r.repositories.LockRepositories(txCtx, []string{repositoryID}); err != nil {
			return err
		}
		if err := r.projects.CheckRepositoryRemoval(txCtx, repositoryID, user); err != nil {
			return err
		}
		return r.repositories.DeleteRepository(txCtx, repositoryID)
	})
}

// PublishReferences prevents a concurrent removal from succeeding between the
// initial catalog snapshot and the transaction adding the references.
func (r *RepositoryLifecycle) PublishReferences(ctx context.Context, ids []string, publish func(context.Context) error) error {
	return r.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		if err := r.repositories.LockRepositories(txCtx, ids); err != nil {
			return err
		}
		return publish(txCtx)
	})
}
