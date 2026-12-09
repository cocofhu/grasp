// Package api describes the read and capture contracts for workspace changes.
package api

import (
	"context"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/plugin"
)

// Enabled is the contribution of the workspace changes feature plugin.
type Enabled struct{}

// Feature is provided by the workspace changes plugin. Without it the server
// records no turn snapshots and the change views report the feature as
// unavailable; the owned tables and owner cleanup stay in place.
var Feature = plugin.NewSlot[Enabled]("workspace changes")

// OwnerKind identifies which lifetime a workspace change belongs to.
//
//grasp:enum
type OwnerKind string

const (
	RunOwner  OwnerKind = "run"
	SoloOwner OwnerKind = "solo"
)

// Scope describes the owner and repositories of a captured workspace.
type Scope struct {
	Kind                       OwnerKind
	OwnerID, Workspace, NodeID string
	Generation, Iteration      int
	Repos                      []Repo
}

type Repo struct {
	Name, RepoDirName, RepoURL string
}

// Trees holds references needed to compare a workspace across a turn.
type Trees map[string]Tree

type Tree struct {
	Ref    string
	Head   string
	Branch string
	Pack   string `json:"pack,omitempty"`
}

type Reader interface {
	List(ctx context.Context, scope Scope, workspace, turnID string, turn bool) (View, error)
	File(ctx context.Context, kind OwnerKind, ownerID, snapshotID, fileID string) (File, error)
}

// Capture is bound to a single workspace by the caller's adapter.
type Capture interface {
	Initialize(ctx context.Context, scope Scope)
	Begin(ctx context.Context, scope Scope) Trees
	Finish(ctx context.Context, scope Scope, turnID string, before Trees, interrupted bool)
	Refresh(ctx context.Context, scope Scope) error
}

type OwnerDeleter interface {
	DeleteOwner(ctx context.Context, kind OwnerKind, ownerID string) error
}

// ErrUnavailable describes a workspace that cannot currently be refreshed.
var ErrUnavailable = apperr.New(http.StatusConflict, apperr.WorkspaceUnavailable, "workspace is unavailable", nil)

// ViewStatus describes the current state of the comparison view.
//
//grasp:enum
type ViewStatus string

const (
	ViewNoRepositories ViewStatus = "no_repositories"
	ViewUnavailable    ViewStatus = "unavailable"
	ViewPending        ViewStatus = "pending"
	ViewReady          ViewStatus = "ready"
)

type Workspace struct {
	ID         string    `json:"id"`
	NodeID     string    `json:"nodeId,omitempty"`
	CapturedAt time.Time `json:"capturedAt"`
}

type View struct {
	Status     ViewStatus  `json:"status"`
	Snapshot   *Snapshot   `json:"snapshot,omitempty"`
	Workspaces []Workspace `json:"workspaces,omitempty"`
}

type File struct {
	Patch  *string `json:"patch,omitempty"`
	Before *string `json:"before,omitempty"`
	After  *string `json:"after,omitempty"`
}

type Snapshot struct {
	ID          string           `json:"id"`
	Workspace   string           `json:"workspace"`
	NodeID      string           `json:"nodeId,omitempty"`
	Iteration   int              `json:"iteration,omitempty"`
	TurnID      string           `json:"turnId,omitempty"`
	Interrupted bool             `json:"interrupted,omitempty"`
	CapturedAt  time.Time        `json:"capturedAt"`
	Repos       []RepositoryDiff `json:"repos"`
}

type RepositoryDiff struct {
	Name        string        `json:"name"`
	Directory   string        `json:"directory"`
	Branch      string        `json:"branch"`
	BaseBranch  string        `json:"baseBranch"`
	BaseSHA     string        `json:"baseSha"`
	HeadSHA     string        `json:"headSha"`
	From        string        `json:"from"`
	To          string        `json:"to"`
	Unavailable bool          `json:"unavailable,omitempty"`
	Added       int           `json:"added"`
	Deleted     int           `json:"deleted"`
	FileCount   int           `json:"fileCount"`
	Files       []ChangedPath `json:"files"`
}

type ChangedPath struct {
	ID           string `json:"id"`
	Path         string `json:"path"`
	PreviousPath string `json:"previousPath,omitempty"`
	Status       string `json:"status"`
	Added        *int   `json:"added"`
	Deleted      *int   `json:"deleted"`
	HasPatch     bool   `json:"hasPatch"`
	HasBefore    bool   `json:"hasBefore"`
	HasAfter     bool   `json:"hasAfter"`
}
