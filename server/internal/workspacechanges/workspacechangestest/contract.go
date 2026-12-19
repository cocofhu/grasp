package workspacechangestest

import (
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
)

const (
	contractOwner      = "contract-owner"
	pendingOwner       = "pending-owner"
	reservedOwner      = "reserved-owner"
	otherOwner         = "other-owner"
	currentGeneration  = 2
	previousGeneration = 1
	currentSummary     = "summary-z"
	olderSummary       = "summary-a"
	historicSummary    = "summary-historic"
	changedFile        = "file-body"
	metadataFile       = "file-metadata"
	missingBodyFile    = "file-missing-body"
	modifiedGitStatus  = "M"
)

// TestReaderContract exercises one read-only candidate loaded with the same
// baseline and snapshot fixtures as the in-memory reader.
func TestReaderContract(t *testing.T, candidate func(*testing.T, ReaderFixture) api.Reader) {
	t.Helper()
	r := candidate(t, contractFixture())
	t.Run("selection_and_availability", func(t *testing.T) { checkSelections(t, r) })
	t.Run("payload_and_not_found", func(t *testing.T) { checkPayload(t, r) })
}

func contractScope(kind api.OwnerKind, owner string, generation int) api.Scope {
	return api.Scope{
		Kind: kind, OwnerID: owner, Generation: generation, Workspace: owner,
		Repos: []api.Repo{{Name: "Project", RepoDirName: "project"}},
	}
}

func contractFixture() ReaderFixture {
	scope := contractScope(api.SpaceOwner, contractOwner, currentGeneration)
	pending := contractScope(api.SpaceOwner, pendingOwner, currentGeneration)
	reserved := contractScope(api.SpaceOwner, reservedOwner, currentGeneration)
	historic := contractScope(api.SpaceOwner, contractOwner, previousGeneration)
	now := time.Now().UTC()
	build := func(scope api.Scope, id string, stamp time.Time) SnapshotFixture {
		return SnapshotFixture{Scope: scope, Snapshot: api.Snapshot{ID: id, Workspace: scope.Workspace, CapturedAt: stamp, Repos: contractDiffs()}, Files: map[string]api.File{changedFile: contractFile()}}
	}
	old := build(scope, olderSummary, now.Add(-time.Hour))
	old.Snapshot.Repos = nil
	return ReaderFixture{
		Baselines: []BaselineFixture{{Scope: pending, Trees: api.Trees{"project": {Ref: "base"}}}, {Scope: reserved}},
		Snapshots: []SnapshotFixture{old, build(scope, currentSummary, now), build(historic, historicSummary, now)},
	}
}

func checkSelections(t *testing.T, r api.Reader) {
	for owner, status := range map[string]api.ViewStatus{contractOwner: api.ViewReady, pendingOwner: api.ViewPending, reservedOwner: api.ViewUnavailable, otherOwner: api.ViewUnavailable} {
		scope := contractScope(api.SpaceOwner, owner, currentGeneration)
		view, err := r.List(t.Context(), scope, "")
		if err != nil || view.Status != status {
			t.Fatalf("owner=%s got %+v, %v", owner, view, err)
		}
		if owner == contractOwner && (view.Snapshot == nil || view.Snapshot.ID != currentSummary) {
			t.Fatalf("wrong snapshot %+v", view.Snapshot)
		}
		scope.Repos = nil
		view, err = r.List(t.Context(), scope, "")
		if err != nil || view.Status != api.ViewNoRepositories {
			t.Fatalf("missing repositories %+v, %v", view, err)
		}
	}
}

func contractDiffs() []api.RepositoryDiff {
	zero := 0
	return []api.RepositoryDiff{
		{
			Name: "Project", Directory: "project", Branch: "feature", BaseBranch: "main",
			BaseSHA: "base-commit", HeadSHA: "head-commit", From: "before-tree", To: "after-tree",
			Added: 0, Deleted: 2, FileCount: 3,
			Files: []api.ChangedPath{
				{ID: changedFile, Path: "renamed.txt", PreviousPath: "old.txt", Status: modifiedGitStatus, Added: &zero, HasPatch: true, HasAfter: true},
				{ID: metadataFile, Path: "binary.bin", Status: modifiedGitStatus},
				{ID: missingBodyFile, Path: "payload-lost.txt", Status: modifiedGitStatus, HasBefore: true},
			},
		},
		{Name: "Empty", Directory: "empty", Files: []api.ChangedPath{}},
		{Name: "Legacy", Directory: "legacy", Files: nil},
	}
}

func contractFile() api.File {
	empty, after := "", "modified\n"
	return api.File{Patch: &empty, After: &after}
}

func checkPayload(t *testing.T, r api.Reader) {
	t.Helper()
	scope := contractScope(api.SpaceOwner, contractOwner, currentGeneration)
	view, err := r.List(t.Context(), scope, "")
	if err != nil || view.Snapshot == nil {
		t.Fatalf("List ready snapshot = %+v, %v", view, err)
	}
	if want := contractDiffs(); !reflect.DeepEqual(view.Snapshot.Repos, want) {
		t.Errorf("List repositories = %+v, want %+v", view.Snapshot.Repos, want)
	}

	file, empty := contractFile(), api.File{}
	for _, c := range []struct {
		name                    string
		kind                    api.OwnerKind
		owner, snapshot, fileID string
		want                    *api.File
	}{
		{"empty_patch_absent_before_and_present_after", api.SpaceOwner, contractOwner, currentSummary, changedFile, &file},
		{"metadata_without_a_content_row", api.SpaceOwner, contractOwner, currentSummary, metadataFile, &empty},
		{"historic_file_remains_addressable", api.SpaceOwner, contractOwner, historicSummary, changedFile, &file},
		{"missing_snapshot", api.SpaceOwner, contractOwner, "missing", changedFile, nil},
		{"wrong_owner", api.SpaceOwner, otherOwner, currentSummary, changedFile, nil},

		{"file_in_other_snapshot", api.SpaceOwner, contractOwner, olderSummary, changedFile, nil},
		{"missing_content_row", api.SpaceOwner, contractOwner, currentSummary, missingBodyFile, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := r.File(t.Context(), c.kind, c.owner, c.snapshot, c.fileID)
			if c.want != nil {
				if err != nil || !reflect.DeepEqual(got, *c.want) {
					t.Fatalf("File = %+v, %v, want %+v", got, err, *c.want)
				}
				return
			}
			var failure *apperr.Error
			if !errors.As(err, &failure) || failure.Status != http.StatusNotFound || failure.Code != apperr.WorkspaceChangeNotFound {
				t.Fatalf("File error = %v, want coded workspace change not found", err)
			}
		})
	}
}
