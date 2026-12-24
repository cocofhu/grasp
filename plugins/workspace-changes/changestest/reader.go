// Package changestest provides fixtures and a query contract for workspace changes.
package changestest

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	workspacechangescodes "github.com/cocofhu/grasp/plugins/workspace-changes/api/errcodes"
)

// ReaderFixture describes stored comparisons and baseline claims.
type ReaderFixture struct {
	Baselines []BaselineFixture
	Snapshots []SnapshotFixture
}

// BaselineFixture uses the owner and generation from Scope. An empty Trees
// map represents a baseline claimed before a successful first capture.
type BaselineFixture struct {
	Scope changesapi.Scope
	Trees changesapi.Trees
}

// SnapshotFixture uses the owner and generation from Scope. Files contains
// only persisted content rows, keyed by the file ID inside Snapshot.
type SnapshotFixture struct {
	Scope    changesapi.Scope
	Snapshot changesapi.Snapshot
	Files    map[string]changesapi.File
}

type scopeKey struct {
	owner      string
	generation int
}

func key(scope changesapi.Scope) scopeKey {
	return scopeKey{scope.SpaceID, scope.Generation}
}

type fileKey struct {
	owner, snapshot, file string
}

type reader struct {
	captured  map[scopeKey]bool
	snapshots map[scopeKey][]changesapi.Snapshot
	files     map[fileKey]changesapi.File
}

// NewReader returns a read-only in-memory implementation bound to fixture.
func NewReader(fixture ReaderFixture) changesapi.Reader {
	r := &reader{
		captured:  make(map[scopeKey]bool),
		snapshots: make(map[scopeKey][]changesapi.Snapshot),
		files:     make(map[fileKey]changesapi.File),
	}
	for _, baseline := range fixture.Baselines {
		r.captured[key(baseline.Scope)] = len(baseline.Trees) > 0
	}
	for _, entry := range fixture.Snapshots {
		scope := key(entry.Scope)
		r.snapshots[scope] = append(r.snapshots[scope], cloneSnapshot(entry.Snapshot))
		for _, repository := range entry.Snapshot.Repos {
			for _, path := range repository.Files {
				body, exists := entry.Files[path.ID]
				var file changesapi.File
				if path.HasPatch || path.HasBefore || path.HasAfter {
					if !exists {
						continue
					}
					file = changesapi.File{
						Patch:  presentContent(path.HasPatch, body.Patch),
						Before: presentContent(path.HasBefore, body.Before),
						After:  presentContent(path.HasAfter, body.After),
					}
				}
				r.files[fileKey{scope.owner, entry.Snapshot.ID, path.ID}] = file
			}
		}
	}
	for _, snapshots := range r.snapshots {
		slices.SortFunc(snapshots, func(a, b changesapi.Snapshot) int {
			if byTime := b.CapturedAt.Compare(a.CapturedAt); byTime != 0 {
				return byTime
			}
			return cmp.Compare(b.ID, a.ID)
		})
	}
	return r
}

func (r *reader) List(ctx context.Context, scope changesapi.Scope, workspace string) (changesapi.View, error) {
	if len(scope.Repos) == 0 {
		return changesapi.View{Status: changesapi.ViewNoRepositories}, nil
	}
	view := changesapi.View{Status: changesapi.ViewUnavailable}
	if err := ctx.Err(); err != nil {
		return view, apperr.Wrap(err, http.StatusServiceUnavailable, workspacechangescodes.WorkspaceChangesUnavailable, "workspace changes unavailable", nil)
	}
	snapshots := r.snapshots[key(scope)]
	for _, snapshot := range snapshots {
		if workspace != "" && snapshot.Workspace != workspace {
			continue
		}
		copy := cloneSnapshot(snapshot)
		view.Status, view.Snapshot = changesapi.ViewReady, &copy
		return view, nil
	}
	if r.captured[key(scope)] {
		view.Status = changesapi.ViewPending
	}
	return view, nil
}

func (r *reader) File(ctx context.Context, spaceID, snapshotID, fileID string) (changesapi.File, error) {
	if err := ctx.Err(); err != nil {
		return changesapi.File{}, apperr.Wrap(err, http.StatusServiceUnavailable, workspacechangescodes.WorkspaceChangesUnavailable, "workspace changes unavailable", nil)
	}
	file, ok := r.files[fileKey{spaceID, snapshotID, fileID}]
	if !ok {
		return changesapi.File{}, apperr.New(http.StatusNotFound, workspacechangescodes.WorkspaceChangeNotFound, "workspace change not found", nil)
	}
	return changesapi.File{Patch: clonePointer(file.Patch), Before: clonePointer(file.Before), After: clonePointer(file.After)}, nil
}

func presentContent(has bool, data *string) *string {
	if !has {
		return nil
	}
	if data == nil {
		return new(string)
	}
	return clonePointer(data)
}

func cloneSnapshot(snapshot changesapi.Snapshot) changesapi.Snapshot {
	snapshot.Repos = slices.Clone(snapshot.Repos)
	for i := range snapshot.Repos {
		repo := &snapshot.Repos[i]
		repo.Files = slices.Clone(repo.Files)
		for j := range repo.Files {
			path := &repo.Files[j]
			path.Added, path.Deleted = clonePointer(path.Added), clonePointer(path.Deleted)
		}
	}
	return snapshot
}

func clonePointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
