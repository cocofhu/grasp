package capture

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

// BindCapture supplies the capture API at the point a workspace is attached.
type BindCapture func(worktree.Snapshots) changesapi.Capture

// SpaceScope identifies a physical checkout independently of a conversation
// and of the current sandbox generation.
func SpaceScope(spaceID, sessionID string, repos []reporef.SessionRepo) changesapi.Scope {
	return changesapi.Scope{SpaceID: spaceID, SessionID: sessionID, Workspace: spaceID, Repos: repoRefs(repos)}
}

func repoRefs(repos []reporef.SessionRepo) []changesapi.Repo {
	if repos == nil {
		return nil
	}
	refs := make([]changesapi.Repo, len(repos))
	for i, repo := range repos {
		refs[i] = changesapi.Repo{Name: repo.Name, RepoDirName: repo.RepoDirName, RepoURL: repo.RepoURL}
	}
	return refs
}

type Hooks struct {
	Reader changesapi.Reader
	Bind   BindCapture
	Retire func(*gorm.DB, []string) error
}

var Observers = registry.NewSlot[Hooks]("workspace observers")
