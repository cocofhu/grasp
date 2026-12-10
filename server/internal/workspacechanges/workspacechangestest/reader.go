// Package workspacechangestest provides fixtures and a query contract for workspace changes.
package workspacechangestest

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
)

// ReaderFixture describes stored comparisons and baseline claims.
type ReaderFixture struct {
	Baselines []BaselineFixture
	Snapshots []SnapshotFixture
}

// BaselineFixture uses the owner and generation from Scope. An empty Trees
// map represents a baseline claimed before a successful first capture.
type BaselineFixture struct {
	Scope api.Scope
	Trees api.Trees
}

// SnapshotFixture uses the owner and generation from Scope. Files contains
// only persisted content rows, keyed by the file ID inside Snapshot.
type SnapshotFixture struct {
	Scope    api.Scope
	Snapshot api.Snapshot
	Files    map[string]api.File
}

type scopeKey struct {
	kind       api.OwnerKind
	owner      string
	generation int
}

func key(scope api.Scope) scopeKey {
	return scopeKey{scope.Kind, scope.OwnerID, scope.Generation}
}

type fileKey struct {
	kind                  api.OwnerKind
	owner, snapshot, file string
}

type reader struct {
	captured  map[scopeKey]bool
	snapshots map[scopeKey][]api.Snapshot
	files     map[fileKey]api.File
}

// NewReader returns a read-only in-memory implementation bound to fixture.
func NewReader(fixture ReaderFixture) api.Reader {
	r := &reader{
		captured:  make(map[scopeKey]bool),
		snapshots: make(map[scopeKey][]api.Snapshot),
		files:     make(map[fileKey]api.File),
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
				var file api.File
				if path.HasPatch || path.HasBefore || path.HasAfter {
					if !exists {
						continue
					}
					file = api.File{
						Patch:  presentContent(path.HasPatch, body.Patch),
						Before: presentContent(path.HasBefore, body.Before),
						After:  presentContent(path.HasAfter, body.After),
					}
				}
				r.files[fileKey{scope.kind, scope.owner, entry.Snapshot.ID, path.ID}] = file
			}
		}
	}
	for _, snapshots := range r.snapshots {
		slices.SortFunc(snapshots, func(a, b api.Snapshot) int {
			if byTime := b.CapturedAt.Compare(a.CapturedAt); byTime != 0 {
				return byTime
			}
			return cmp.Compare(b.ID, a.ID)
		})
	}
	return r
}

func (r *reader) List(ctx context.Context, scope api.Scope, workspace, turnID string, turn bool) (api.View, error) {
	if len(scope.Repos) == 0 {
		return api.View{Status: api.ViewNoRepositories}, nil
	}
	view := api.View{Status: api.ViewUnavailable}
	if err := ctx.Err(); err != nil {
		return view, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.WorkspaceChangesUnavailable, "workspace changes unavailable", nil)
	}
	snapshots := r.snapshots[key(scope)]
	if !turn {
		view.Workspaces = workspaceChoices(snapshots)
		for _, choice := range view.Workspaces {
			if workspace == "" && choice.NodeID == scope.NodeID {
				workspace = choice.ID
			}
		}
	}
	for _, snapshot := range snapshots {
		if (snapshot.TurnID != "") != turn || workspace != "" && snapshot.Workspace != workspace ||
			turnID != "" && snapshot.TurnID != turnID {
			continue
		}
		if turn && (snapshot.NodeID != scope.NodeID || snapshot.Iteration != scope.Iteration) {
			continue
		}
		copy := cloneSnapshot(snapshot)
		view.Status, view.Snapshot = api.ViewReady, &copy
		return view, nil
	}
	if !turn && r.captured[key(scope)] {
		view.Status = api.ViewPending
	}
	return view, nil
}

func workspaceChoices(snapshots []api.Snapshot) []api.Workspace {
	choices := make([]api.Workspace, 0)
	seen := make(map[string]bool)
	for _, snapshot := range snapshots {
		if snapshot.TurnID == "" && !seen[snapshot.Workspace] {
			choices = append(choices, api.Workspace{ID: snapshot.Workspace, NodeID: snapshot.NodeID, CapturedAt: snapshot.CapturedAt})
			seen[snapshot.Workspace] = true
		}
	}
	return choices
}

func (r *reader) File(ctx context.Context, kind api.OwnerKind, ownerID, snapshotID, fileID string) (api.File, error) {
	if err := ctx.Err(); err != nil {
		return api.File{}, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.WorkspaceChangesUnavailable, "workspace changes unavailable", nil)
	}
	file, ok := r.files[fileKey{kind, ownerID, snapshotID, fileID}]
	if !ok {
		return api.File{}, apperr.New(http.StatusNotFound, apperr.WorkspaceChangeNotFound, "workspace change not found", nil)
	}
	return api.File{Patch: clonePointer(file.Patch), Before: clonePointer(file.Before), After: clonePointer(file.After)}, nil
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

func cloneSnapshot(snapshot api.Snapshot) api.Snapshot {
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
