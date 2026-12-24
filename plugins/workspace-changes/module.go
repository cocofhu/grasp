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

// Resident connects turn capture and the final comparison before backup.
func (m *Module) Resident() capture.Resident {
	return capture.Resident{Bind: m.Bind, Archive: archiveCheckouts(m.Bind)}
}

// Archive failures must not block the sandbox's own recovery point.
func archiveCheckouts(bind capture.BindCapture) func(context.Context, capture.VisitCheckouts) {
	return func(ctx context.Context, visit capture.VisitCheckouts) {
		_ = visit(func(checkout capture.Checkout) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			guest, err := checkout.Open()
			if err != nil {
				return err
			}
			bind(guest).Finish(ctx, capture.SpaceScope(checkout.SpaceID, "", checkout.Repos))
			return nil
		})
	}
}

func (m *Module) Bind(sb capture.Guest) changesapi.Capture {
	if sb == nil {
		return app.Bind(nil, nil)
	}
	return app.Bind(m.service, &app.WorkspaceGit{Guest: sb})
}

// Close waits for background work to release its resources.
func (m *Module) Close(ctx context.Context) error { return m.cleanup.Close(ctx) }
