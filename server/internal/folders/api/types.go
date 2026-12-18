// Package api defines folder membership and task workspace operations.
package api

import (
	"context"

	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/repository"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

// Catalog supplies authorized clone descriptors. Projects retain ownership of
// repository configuration and credentials.
type Catalog interface {
	Snapshot([]repository.RepoChoice) ([]repository.SessionRepo, error)
	Get(string) (*projectapi.Project, error)
	PublishReferences(ctx context.Context, ids []string, publish func(context.Context) error) error
}

// ProjectReferences checks all owners but only discloses the caller's locations.
type ProjectReferences interface {
	CheckProjectRemoval(ctx context.Context, projectID, user string) error
}

// Acquire wakes a folder's sandbox for a Git operation and temporarily inhibits
// idle reclamation. The caller releases the lease even on partial failures.
type Acquire func(ctx context.Context, user, folderID string, repos []repository.SessionRepo) (*sandboxgw.Sandbox, func(), error)

// Service exposes operations shared by authenticated requests and workspace
// tools. No caller supplies an absolute directory or an arbitrary Git URL.
type Service interface {
	Resolve(ctx context.Context, user, folderID, spaceID string) (Location, error)
	LockSession(ctx context.Context, user string, location Location) error
	CreateSpace(ctx context.Context, user, folderID string, in SpaceInput) (Space, error)
	Validate(ctx context.Context, user, folderID string, sandbox *sandboxgw.Sandbox) error
	List(ctx context.Context, user string) ([]Folder, error)
}

// Location keeps the sandbox-wide clone list independent from the working
// directory and checked-out branches visible to a session.
type Location struct {
	FolderID   string
	SpaceID    string
	Dir        string
	Ready      bool
	Repos      []repository.SessionRepo
	SpaceRepos []repository.SessionRepo
}

type Folder struct {
	SetupScripts   map[string]string `json:"setupScripts,omitempty"`
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Personal       bool              `json:"personal"`
	DefaultSpaceID string            `json:"defaultSpaceId"`
	Spaces         []Space           `json:"spaces"`
}

type Space struct {
	Hidden         bool   `json:"hidden,omitempty"`
	RemovalPending bool   `json:"removalPending,omitempty"`
	ID             string `json:"id"`
	FolderID       string `json:"folderId"`
	ParentID       string `json:"parentId,omitempty"`
	Name           string `json:"name"`
	Ready          bool   `json:"ready"`
	Repos          []Repo `json:"repos"`
}

// Repo is a public view of a single working tree, without credentials or URLs.
type Repo struct {
	Setup            *Setup   `json:"setup,omitempty"`
	ProjectID        string   `json:"projectId"`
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

type FolderInput struct {
	RequestID string                  `json:"requestId"`
	Name      string                  `json:"name"`
	Repos     []repository.RepoChoice `json:"repos,omitempty"`
}

// SpaceInput.Repos distinguishes inheritance (nil) from an explicit empty
// working directory. Preserve that distinction in the idempotency digest.
type SpaceInput struct {
	ParentID  string `json:"parentId"`
	RequestID string `json:"requestId"`
	Name      string `json:"name"`
	Branch    string `json:"branch,omitempty"`
	Repos     []Pick `json:"repos"`
}

type Pick struct {
	ProjectID string `json:"projectId"`
	BaseRef   string `json:"baseRef,omitempty"`
	Branch    string `json:"branch,omitempty"`
	// Required defaults to true for new and existing workspaces.
	Required *bool `json:"required,omitempty"`
}

type RetryInput struct {
	Repos   []RetryPick `json:"repos,omitempty"`
	Exclude []string    `json:"exclude,omitempty"`
}

// RetryPick distinguishes an omitted base (keep the last resolution) from
// an explicitly cleared one (resolve main or the project default again).
type RetryPick struct {
	ProjectID string  `json:"projectId"`
	BaseRef   *string `json:"baseRef,omitempty"`
	Branch    string  `json:"branch,omitempty"`
}

type ReviewInput struct {
	ProjectID   string `json:"projectId"`
	TargetID    string `json:"targetId"`
	SummaryOnly bool   `json:"summaryOnly,omitempty"`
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
