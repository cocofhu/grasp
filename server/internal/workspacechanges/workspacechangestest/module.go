package workspacechangestest

import (
	"context"

	runowner "github.com/cocofhu/grasp/internal/run/workspaceowner"
	soloowner "github.com/cocofhu/grasp/internal/solo/workspaceowner"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	"gorm.io/gorm"
)

// NewModule binds real owner reads and locks for SQLite integration tests.
func NewModule(db *gorm.DB) *workspacechanges.Module {
	return workspacechanges.New(db, 0, workspacechanges.Owners{
		RunEnabled: func(ctx context.Context, id string) (bool, error) { return runowner.Enabled(ctx, db, id) },
		LockRun:    runowner.Lock,
		LockSolo:   soloowner.Lock,
	})
}
