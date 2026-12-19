package capture

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/app"
)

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
