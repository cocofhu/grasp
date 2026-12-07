package workspacechanges

import implementation "github.com/cocofhu/grasp/internal/workspacechanges/internal/app"

// Service records changes and serves the retained archive.
type Service = implementation.Service

// Scope selects one owner's generation and workspace.
type Scope = implementation.Scope

// Trees carries Git references captured before the turn.
type Trees = implementation.Trees

// Workspace identifies a recorded checkout available for review.
type Workspace = implementation.Workspace

// View contains the current snapshot and the recorded checkout choices.
type View = implementation.View

// ViewStatus reports the availability of a comparison.
type ViewStatus = implementation.ViewStatus

// File preserves the distinction between missing content and an empty file.
type File = implementation.File

const (
	ViewNoRepositories = implementation.ViewNoRepositories
	ViewUnavailable    = implementation.ViewUnavailable
	ViewReady          = implementation.ViewReady
	ViewPending        = implementation.ViewPending
)

var (
	New            = implementation.New
	DeleteOwner    = implementation.DeleteOwner
	ErrUnavailable = implementation.ErrUnavailable
)
