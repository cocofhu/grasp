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

// Turn compares one run turn's workspace, from the first sandbox the turn
// attaches to until it ends. A replacement workspace starts its own comparison.
type Turn struct {
	capture BindCapture
	scope   api.Scope
	sb      *sandbox.Sandbox
	before  api.Trees
}

// TrackTurn starts the comparison for a turn in scope.
func TrackTurn(capture BindCapture, scope api.Scope) *Turn {
	return &Turn{capture: capture, scope: scope}
}

// Attach captures before a restored session replays history or contacts the model.
func (t *Turn) Attach(ctx context.Context, sb *sandbox.Sandbox) {
	if t == nil || sb == nil {
		return
	}
	t.sb = sb
	if t.scope.Workspace == sb.Name {
		return
	}
	t.scope.Workspace = sb.Name
	t.before = t.capture.For(sb).Begin(ctx, t.scope)
}

// Finish records the turn's snapshot against the last attached workspace.
func (t *Turn) Finish(ctx context.Context, turnID string, interrupted bool) {
	t.capture.For(t.sb).Finish(ctx, t.scope, turnID, t.before, interrupted)
}

// NewOwnerDeletion binds the workspace changes cleanup to its owning row lock.
func NewOwnerDeletion(db *gorm.DB, lockOwner func(context.Context, string) error) api.OwnerDeleter {
	return app.NewOwnerDeletion(db, lockOwner)
}

// Deletion binds the workspace changes API to the owner's existing transaction.
func Deletion(tx *gorm.DB, lockOwner func(*gorm.DB, string) error) api.OwnerDeleter {
	return app.Deletion(tx, lockOwner)
}

func RunScope(runID, workspace, nodeID string, iteration int, repos []models.SessionRepo) api.Scope {
	return api.Scope{Kind: api.RunOwner, OwnerID: runID, Workspace: workspace, NodeID: nodeID, Iteration: iteration, Repos: repoRefs(repos)}
}

func SoloScope(sessionID string, generation int, repos []models.SessionRepo) api.Scope {
	return api.Scope{Kind: api.SoloOwner, OwnerID: sessionID, Generation: generation, Repos: repoRefs(repos)}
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
