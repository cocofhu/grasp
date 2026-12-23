// Package changes binds the workspace changes application to the server.
package changes

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/app"
)

type Owners = app.Owners

type Module struct {
	service         *app.Service
	cleanup         lifecycle.Loop
	cleanupInterval time.Duration
}

func New(db *gorm.DB, maxPackBytes int64, owners Owners) *Module {
	return &Module{service: app.New(db, maxPackBytes, owners), cleanupInterval: defaultCleanupInterval}
}

func (m *Module) Reader() changesapi.Reader { return m.service }

func (m *Module) RunCleanup(ctx context.Context) { m.service.RunCleanup(ctx, m.cleanupInterval) }

// Start schedules archive cleanup with the same immediate first collection.
func (m *Module) Start(ctx context.Context) { m.cleanup.Start(ctx, m.RunCleanup) }

// Stop cancels archive cleanup at the drain boundary.
func (m *Module) Stop() { m.cleanup.Stop() }

func (m *Module) Bind(sb capture.Guest) changesapi.Capture {
	if sb == nil {
		return app.Bind(nil, nil)
	}
	return app.Bind(m.service, &app.WorkspaceGit{Guest: sb})
}

// Close waits for background work to release its resources.
func (m *Module) Close(ctx context.Context) error { return m.cleanup.Close(ctx) }
