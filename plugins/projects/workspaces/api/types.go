// Package api defines project membership and task workspace operations.
package api

import (
	"context"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

// Catalog supplies authorized clone descriptors. Repositories retain ownership of
// repository configuration and credentials.
type Catalog interface {
	Snapshot([]reporef.RepoChoice) ([]reporef.SessionRepo, error)
	Get(string) (*repositoryapi.Repository, error)
	PublishReferences(ctx context.Context, ids []string, publish func(context.Context) error) error
}

// RepositoryReferences checks all owners but only discloses the caller's locations.
type RepositoryReferences interface {
	CheckRepositoryRemoval(ctx context.Context, repositoryID, user string) error
}

// Acquire wakes a project's sandbox for a Git operation and temporarily inhibits
// idle reclamation. The caller releases the lease even on partial failures.
type Acquire func(ctx context.Context, projectOwner, projectID string, repos []reporef.SessionRepo) (worktree.Client, func(), error)

// Service exposes operations shared by authenticated requests and workspace
// tools. No caller supplies an absolute directory or an arbitrary Git URL.
type Service interface {
	Resolve(ctx context.Context, actor, projectID, spaceID string) (Location, error)
	LockSession(ctx context.Context, actor string, location Location) error
	CreateSpace(ctx context.Context, user, projectID string, in SpaceInput) (Space, error)
	Validate(ctx context.Context, user, projectID string, sandbox worktree.Validator) error
	List(ctx context.Context, user string) ([]Project, error)
}

// Location keeps the sandbox-wide clone list independent from the working
// directory and checked-out branches visible to a session.
type Location struct {
	// ProjectOwner binds sandbox allocation to the resolved project. The
	// caller must still pass the authenticated actor to LockSession.
	ProjectOwner  string `json:"-"`
	TaskID        string
	WorkspaceKind workspaceapi.WorkspaceKind
	ProjectID     string
	SpaceID       string
	Dir           string
	Ready         bool
	Repos         []reporef.SessionRepo
	SpaceRepos    []reporef.SessionRepo
}

// ProjectIcon stores a named vector or a normalized PNG data URL.
type ProjectIcon struct {
	Type  ProjectIconType `json:"type"`
	Name  string          `json:"name"`
	Color int             `json:"color"`
}

//grasp:enum
type ProjectIconType string

const (
	IconPreset ProjectIconType = "preset"
	IconGlyph  ProjectIconType = "icon"
	IconImage  ProjectIconType = "image"
)

// AccessEvent contains only server-selected labels, stable identifiers and
// the result. Commands, request bodies and credentials stay outside audit.
type AccessEvent struct {
	Actor, ProjectID, Action, Operation string
	Failed                              bool
}

type Project struct {
	Shared         bool              `json:"shared,omitempty"`
	Execution      bool              `json:"execution,omitempty"`
	Collaborative  bool              `json:"collaborative,omitempty"`
	Icon           *ProjectIcon      `json:"icon,omitempty"`
	Revision       int64             `json:"revision"`
	SetupScripts   map[string]string `json:"setupScripts,omitempty"`
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	DefaultSpaceID string            `json:"defaultSpaceId"`
	Spaces         []Space           `json:"spaces"`
}

type Space struct {
	TaskID         string                     `json:"taskId"`
	Kind           workspaceapi.WorkspaceKind `json:"kind"`
	Revision       int64                      `json:"revision"`
	RemovalPending bool                       `json:"removalPending,omitempty"`
	ID             string                     `json:"id"`
	ProjectID      string                     `json:"projectId"`
	SourceSpaceID  string                     `json:"sourceSpaceId,omitempty"`
	Name           string                     `json:"name"`
	Ready          bool                       `json:"ready"`
	Repos          []Repo                     `json:"repos"`
}

const NestedRepository = "nestedRepository"

// NestedRepositoryPath identifies the first checkout that blocked publication.
func (s Space) NestedRepositoryPath() string {
	for _, r := range s.Repos {
		if r.Error == NestedRepository {
			return r.ErrorPath
		}
	}
	return ""
}

// Repo is a public view of a single working tree, without credentials or URLs.
type Repo struct {
	Setup            *Setup   `json:"setup,omitempty"`
	RepositoryID     string   `json:"repositoryId"`
	Name             string   `json:"name"`
	RepoDirName      string   `json:"repoDirName"`
	Branch           string   `json:"branch"`
	AutoBranch       bool     `json:"autoBranch,omitempty"`
	Required         *bool    `json:"required,omitempty"`
	BaseRef          string   `json:"baseRef,omitempty"`
	BaseSHA          string   `json:"baseSha,omitempty"`
	Ready            bool     `json:"ready"`
	Error            string   `json:"error,omitempty"`
	ErrorPath        string   `json:"errorPath,omitempty"`
	SkippedFiles     []string `json:"skippedFiles,omitempty"`
	SkippedTruncated bool     `json:"skippedTruncated,omitempty"`
	SkippedChanges   bool     `json:"skippedChanges,omitempty"`
}

type ProjectInput struct {
	Icon      *ProjectIcon         `json:"icon,omitempty"`
	RequestID string               `json:"requestId"`
	Name      string               `json:"name"`
	Repos     []reporef.RepoChoice `json:"repos,omitempty"`
}

// RenameProjectInput uses the project revision captured before editing.
type RenameProjectInput struct {
	Name     string `json:"name"`
	Revision *int64 `json:"revision"`
}

// RenameSpaceInput carries the revision displayed when editing began.
type RenameSpaceInput struct {
	Name     string `json:"name"`
	Revision *int64 `json:"revision"`
}

// ErrSharingChanged signals that a draft must be reviewed before publication.
var ErrSharingChanged = apperr.New(http.StatusConflict, apperr.RequestConflict, "project sharing changed", map[string]any{"reason": "projectSharingChanged"})

// SpaceInput.Repos distinguishes inheritance (nil) from an explicit empty
// working directory. Preserve that distinction in the idempotency digest.
type SpaceInput struct {
	// Checked before workspace creation in the dashboard submission flow.
	ExpectedShared *bool `json:"expectedShared,omitempty"`
	Isolated       bool  `json:"-"`
	// HandoffDigest binds the full task before checkout. Only the internal
	// handoff tool can supply it, never an HTTP workspace creation request.
	HandoffDigest string `json:"-"`
	// ReserveSession binds a session request to its digest in the same
	// transaction as the isolated workspace, before checkout starts.
	ReserveSession func(context.Context) error `json:"-"`
	// SourceSpaceID lets an Agent reuse its current repository selection.
	// Only the project determines where the new workspace belongs.
	SourceSpaceID string `json:"-"`
	RequestID     string `json:"requestId"`
	Name          string `json:"name"`
	Branch        string `json:"branch,omitempty"`
	Repos         []Pick `json:"repos"`
}

type Pick struct {
	RepositoryID string `json:"repositoryId"`
	BaseRef      string `json:"baseRef,omitempty"`
	Branch       string `json:"branch,omitempty"`
	// Required defaults to true for new and existing workspaces.
	Required *bool `json:"required,omitempty"`
}

type RetryInput struct {
	Repos   []RetryPick `json:"repos,omitempty"`
	Exclude []string    `json:"exclude,omitempty"`
}

// RetryPick distinguishes an omitted base (keep the last resolution) from
// an explicitly cleared one (resolve main or the repository default again).
type RetryPick struct {
	RepositoryID string  `json:"repositoryId"`
	BaseRef      *string `json:"baseRef,omitempty"`
	Branch       *string `json:"branch,omitempty"`
}

type ReviewInput struct {
	RepositoryID string `json:"repositoryId"`
	TargetID     string `json:"targetId"`
	SummaryOnly  bool   `json:"summaryOnly,omitempty"`
}

type Review struct {
	ReviewInput
	HeadSHA      string `json:"headSha"`
	TargetSHA    string `json:"targetSha"`
	Branch       string `json:"branch"`
	TargetBranch string `json:"targetBranch"`
	Diff         string `json:"diff"`
	Dirty        bool   `json:"dirty"`
	TargetDirty  bool   `json:"targetDirty"`
	TargetSparse bool   `json:"targetSparse,omitempty"`
	PathBlocked  bool   `json:"pathBlocked,omitempty"`
	Conflict     bool   `json:"conflict"`
	Mergeable    bool   `json:"mergeable"`
	Truncated    bool   `json:"truncated"`
}

type MergeInput struct {
	Branch       string `json:"branch"`
	TargetBranch string `json:"targetBranch"`
	ReviewInput
	HeadSHA   string `json:"headSha"`
	TargetSHA string `json:"targetSha"`
}

type MergeResult struct {
	Merged   bool   `json:"merged"`
	Conflict bool   `json:"conflict"`
	SHA      string `json:"sha"`
}

// AddRepositoryInput fences both the catalog and default workspace.
type AddRepositoryInput struct {
	Revision      int64  `json:"revision"`
	SpaceRevision int64  `json:"spaceRevision"`
	RepositoryID  string `json:"repositoryId"`
	Branch        string `json:"branch,omitempty"`
}
