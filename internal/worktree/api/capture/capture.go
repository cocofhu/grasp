package capture

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/worktree"
	"github.com/cocofhu/grasp/internal/worktree/api"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// BindCapture supplies the capture API at the point a workspace is attached.
type BindCapture func(worktree.Snapshots) api.Capture

// SpaceScope identifies a physical checkout independently of a conversation
// and of the current sandbox generation.
func SpaceScope(spaceID, sessionID string, repos []reporef.SessionRepo) api.Scope {
	return api.Scope{SpaceID: spaceID, SessionID: sessionID, Workspace: spaceID, Repos: repoRefs(repos)}
}

func repoRefs(repos []reporef.SessionRepo) []api.Repo {
	if repos == nil {
		return nil
	}
	refs := make([]api.Repo, len(repos))
	for i, repo := range repos {
		refs[i] = api.Repo{Name: repo.Name, RepoDirName: repo.RepoDirName, RepoURL: repo.RepoURL}
	}
	return refs
}

// Inputs are provided once by the host before session restoration.
type Inputs struct {
	DB        *gorm.DB
	MaxBytes  int64
	LockSpace func(*gorm.DB, string) error
	Members   func(*gorm.DB, string) ([]api.Repo, error)
}
type Hooks struct {
	Reader api.Reader
	Bind   BindCapture
	Retire func(*gorm.DB, []string) error
}

var Workspace = registry.NewSlot[Inputs]("workspace snapshot inputs")
var Observers = registry.NewSlot[Hooks]("workspace observers")
