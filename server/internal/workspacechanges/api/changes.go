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

// Feature enables directory snapshots. No actor or turn is inferred from a Git diff.
var Feature = plugin.NewSlot[Enabled]("workspace changes")

// OwnerKind identifies which lifetime a workspace change belongs to.
//
//grasp:enum
type OwnerKind string

const SpaceOwner OwnerKind = "space"

// Scope describes the owner and repositories of a captured workspace.
type Scope struct {
	Kind                          OwnerKind
	OwnerID, SessionID, Workspace string
	Generation                    int
	Repos                         []Repo
}

type Repo struct {
	BaseSHA                    string
	Name, RepoDirName, RepoURL string
}

// Trees holds references needed to compare a workspace across a turn.
type Trees map[string]Tree

type Tree struct {
	ArchiveID string `json:"archiveId,omitempty"`
	Ref       string
	Head      string
	Branch    string
	Pack      string `json:"pack,omitempty"`
}

type Reader interface {
	List(ctx context.Context, scope Scope, workspace string) (View, error)
	File(ctx context.Context, kind OwnerKind, ownerID, snapshotID, fileID string) (File, error)
}

// Capture is bound to a single workspace by the caller's adapter.
type Capture interface {
	Initialize(ctx context.Context, scope Scope)
	Finish(ctx context.Context, scope Scope)
	Refresh(ctx context.Context, scope Scope) error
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

type View struct {
	Status   ViewStatus `json:"status"`
	Snapshot *Snapshot  `json:"snapshot,omitempty"`
}

type File struct {
	Patch  *string `json:"patch,omitempty"`
	Before *string `json:"before,omitempty"`
	After  *string `json:"after,omitempty"`
}

type Snapshot struct {
	ID         string           `json:"id"`
	Workspace  string           `json:"workspace"`
	CapturedAt time.Time        `json:"capturedAt"`
	Repos      []RepositoryDiff `json:"repos"`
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
