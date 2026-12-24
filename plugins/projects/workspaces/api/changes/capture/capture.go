package capture

import (
	"context"
	"io"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
)

// Guest exposes script execution scoped to the attached workspace.
type Guest interface {
	WorkspacePath() string
	ExecScript(context.Context, time.Duration, string, string) (string, error)
	StreamScript(context.Context, string, string) (io.ReadCloser, error)
	ExecScriptInput(context.Context, time.Duration, string, string, io.Reader) error
}

// BindCapture supplies the capture API at the point a workspace is attached.
type BindCapture func(Guest) changesapi.Capture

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

// Checkout opens one owned worktree on the current resident, without waking it.
type Checkout struct {
	SpaceID string
	Repos   []reporef.SessionRepo
	Open    func() (Guest, error)
}

// VisitCheckouts enumerates each physical checkout once during release.
type VisitCheckouts func(func(Checkout) error) error

// Resident supplies the optional turn and pre-release observers.
type Resident struct {
	Bind    BindCapture
	Archive func(context.Context, VisitCheckouts)
}

type Hooks struct {
	Resident
	Reader changesapi.Reader
	Retire func(*gorm.DB, []string) error
}
