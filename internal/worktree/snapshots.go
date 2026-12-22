package worktree

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/internal/models"
)

// Snapshots captures, compares and restores Git objects in a bound checkout.
type Snapshots interface {
	CaptureWorkspaceTrees(context.Context, []Query) ([]Snapshot, error)
	CompareWorkspaceTrees(context.Context, []Query) ([]Diff, error)
	ExportWorkspaceTree(context.Context, Query) (io.ReadCloser, error)
	RestoreWorkspaceTree(context.Context, Query, io.Reader) error
}

// Snapshot is a frozen Git object and its checkout metadata.
type Snapshot struct {
	Ref         string `json:"ref"`
	Head        string `json:"head"`
	Branch      string `json:"branch"`
	Unavailable bool   `json:"unavailable,omitempty"`
}

type Query struct {
	Directory string `json:"directory"`
	Pin       string `json:"pin,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	TreeOnly  bool   `json:"treeOnly,omitempty"`
}

type Diff struct {
	Added       int        `json:"added"`
	Deleted     int        `json:"deleted"`
	FileCount   int        `json:"fileCount"`
	Unavailable bool       `json:"unavailable"`
	Files       []FileDiff `json:"files"`
}

type FileDiff struct {
	Path         string                       `json:"path"`
	PreviousPath string                       `json:"previousPath"`
	Status       models.WorkspaceChangeStatus `json:"status"`
	Added        *int                         `json:"added"`
	Deleted      *int                         `json:"deleted"`
	Patch        *[]byte                      `json:"patch"`
	Before       *[]byte                      `json:"before"`
	After        *[]byte                      `json:"after"`
}
