// Package api defines project membership and task workspace operations.
package api

import (
	"context"

	"github.com/cocofhu/grasp/internal/worktree"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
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
type Acquire func(ctx context.Context, user, projectID string, repos []reporef.SessionRepo) (worktree.Client, func(), error)

// Service exposes operations shared by authenticated requests and workspace
// tools. No caller supplies an absolute directory or an arbitrary Git URL.
type Service interface {
	Resolve(ctx context.Context, user, projectID, spaceID string) (Location, error)
	LockSession(ctx context.Context, user string, location Location) error
	CreateSpace(ctx context.Context, user, projectID string, in SpaceInput) (Space, error)
	Validate(ctx context.Context, user, projectID string, sandbox worktree.Validator) error
	List(ctx context.Context, user string) ([]Project, error)
}

// Location keeps the sandbox-wide clone list independent from the working
// directory and checked-out branches visible to a session.
type Location struct {
	ProjectID  string
	SpaceID    string
	Dir        string
	Ready      bool
	Repos      []reporef.SessionRepo
	SpaceRepos []reporef.SessionRepo
	// DirectHandoffID must not already identify a child workspace creation.
	DirectHandoffID string
}

type Project struct {
	SetupScripts   map[string]string `json:"setupScripts,omitempty"`
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	DefaultSpaceID string            `json:"defaultSpaceId"`
	Spaces         []Space           `json:"spaces"`
}

type Space struct {
	Hidden         bool   `json:"hidden,omitempty"`
	RemovalPending bool   `json:"removalPending,omitempty"`
	ID             string `json:"id"`
	ProjectID      string `json:"projectId"`
	ParentID       string `json:"parentId,omitempty"`
	Name           string `json:"name"`
	Ready          bool   `json:"ready"`
	Repos          []Repo `json:"repos"`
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
	SkippedFiles     []string `json:"skippedFiles,omitempty"`
	SkippedTruncated bool     `json:"skippedTruncated,omitempty"`
	SkippedChanges   bool     `json:"skippedChanges,omitempty"`
}

type ProjectInput struct {
	RequestID string               `json:"requestId"`
	Name      string               `json:"name"`
	Repos     []reporef.RepoChoice `json:"repos,omitempty"`
}

// SpaceInput.Repos distinguishes inheritance (nil) from an explicit empty
// working directory. Preserve that distinction in the idempotency digest.
type SpaceInput struct {
	// HandoffDigest binds the full task before checkout. Only the internal
	// handoff tool can supply it, never an HTTP workspace creation request.
	HandoffDigest string `json:"-"`
	// CheckHandoff checks for a competing direct admission while the project
	// row is locked. The callback may only read from the current transaction.
	CheckHandoff func(context.Context) error `json:"-"`
	ParentID     string                      `json:"parentId"`
	RequestID    string                      `json:"requestId"`
	Name         string                      `json:"name"`
	Branch       string                      `json:"branch,omitempty"`
	Repos        []Pick                      `json:"repos"`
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
