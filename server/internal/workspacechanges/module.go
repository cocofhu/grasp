// Package workspacechanges binds the workspace changes application to the server.
package workspacechanges

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/shutdown"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/app"
	"gorm.io/gorm"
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

// BindCapture supplies the capture API at the point a workspace is attached.
type BindCapture func(*sandbox.Sandbox) api.Capture

func (bind BindCapture) For(sb *sandbox.Sandbox) api.Capture {
	if bind == nil {
		return app.Bind(nil, nil)
	}
	return bind(sb)
}

// SpaceScope identifies a physical checkout independently of a conversation
// and of the current sandbox generation.
func SpaceScope(spaceID, sessionID string, repos []models.SessionRepo) api.Scope {
	return api.Scope{Kind: api.SpaceOwner, OwnerID: spaceID, SessionID: sessionID, Workspace: spaceID, Repos: repoRefs(repos)}
}

func repoRefs(repos []models.SessionRepo) []api.Repo {
	if repos == nil {
		return nil
	}
	refs := make([]api.Repo, len(repos))
	for i, repo := range repos {
		refs[i] = api.Repo{Name: repo.Name, RepoDirName: repo.RepoDirName, RepoURL: repo.RepoURL}
	}
	return refs
}

// RetireSpaces releases archives when no retained history references a removed space.
func RetireSpaces(tx *gorm.DB, ids []string) error { return app.RetireSpaces(tx, ids) }
