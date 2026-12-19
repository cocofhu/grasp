// Package workspacechanges binds the workspace changes application to the server.
package workspacechanges

import (
	"context"

	"gorm.io/gorm"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/shutdown"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/app"
)

type Owners = app.Owners

type Module struct {
	service *app.Service
	cleanup shutdown.Loop
}

func New(db *gorm.DB, maxPackBytes int64, owners Owners) *Module {
	return &Module{service: app.New(db, maxPackBytes, owners)}
}

func (m *Module) Reader() api.Reader { return m.service }

func (m *Module) RunCleanup(ctx context.Context) { m.service.RunCleanup(ctx) }

// Start schedules archive cleanup with the same immediate first collection.
func (m *Module) Start(ctx context.Context) { m.cleanup.Start(ctx, m.RunCleanup) }

// Stop cancels archive cleanup at the drain boundary.
func (m *Module) Stop() { m.cleanup.Stop() }

func (m *Module) Bind(sb *sandbox.Sandbox) api.Capture {
	if sb == nil {
		return app.Bind(nil, nil)
	}
	return app.Bind(m.service, sb)
}
