package workspacechangestest

import (
	"errors"
	"net/http"
	"reflect"
	"slices"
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
	currentWorktree    = "workspace-main"
	previousWorktree   = "workspace-previous"
	otherWorktree      = "workspace-review"
	currentNode        = "build"
	otherNode          = "review"
	currentSummary     = "summary-z"
	olderSummary       = "summary-a"
	historicSummary    = "summary-historic"
	otherSummary       = "summary-review"
	currentTurn        = "turn-current"
	previousTurn       = "turn-previous"
	previousRunTurn    = "turn-previous-iteration"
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
		Kind: kind, OwnerID: owner, Generation: generation, NodeID: currentNode, Iteration: 3,
		Repos: []api.Repo{{Name: "Project", RepoDirName: "project"}},
	}
}

func contractFixture() ReaderFixture {
	start := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	summary := func(scope api.Scope, id, workspace string, seconds int) SnapshotFixture {
		return SnapshotFixture{Scope: scope, Snapshot: api.Snapshot{
			ID: id, NodeID: scope.NodeID, Iteration: scope.Iteration, Workspace: workspace,
			CapturedAt: start.Add(time.Duration(seconds) * time.Second),
			Repos:      []api.RepositoryDiff{},
		}}
	}
	turn := func(scope api.Scope, id, turnID, workspace string, seconds int) SnapshotFixture {
		out := summary(scope, id, workspace, seconds)
		out.Snapshot.TurnID = turnID
		out.Snapshot.Interrupted = true
		return out
	}

	active := contractScope(api.RunOwner, contractOwner, currentGeneration)
	previousIteration := active
	previousIteration.Iteration--
	side := active
	side.NodeID = otherNode
	history := contractScope(api.RunOwner, contractOwner, previousGeneration)
	ready := summary(active, currentSummary, currentWorktree, 1)
	ready.Snapshot.Repos, ready.Files = contractDiffs(), map[string]api.File{changedFile: contractFile()}
	historic := summary(history, historicSummary, previousWorktree, 10)
	historic.Snapshot.Repos, historic.Files = contractDiffs(), map[string]api.File{changedFile: contractFile()}

	return ReaderFixture{
		Baselines: []BaselineFixture{
			{Scope: contractScope(api.RunOwner, pendingOwner, currentGeneration), Trees: api.Trees{"project": {Ref: "base-ref"}}},
			{Scope: contractScope(api.RunOwner, reservedOwner, currentGeneration)},
		},
		Snapshots: []SnapshotFixture{
			historic,
			summary(active, olderSummary, currentWorktree, 1), // Same capture time, lower ID.
			summary(side, otherSummary, otherWorktree, 2),
			turn(active, previousTurn, "first-turn", previousWorktree, 3),
			turn(active, currentTurn, "next-turn", currentWorktree, 4),
			turn(previousIteration, previousRunTurn, "next-turn", currentWorktree, 5),
			turn(side, "turn-other-node", "next-turn", otherWorktree, 6),
			summary(contractScope(api.SoloOwner, contractOwner, currentGeneration), "summary-solo", currentWorktree, 7),
			summary(contractScope(api.RunOwner, otherOwner, currentGeneration), "summary-other-owner", currentWorktree, 8),
			ready,
		},
	}
}

func checkSelections(t *testing.T, r api.Reader) {
	t.Helper()
	current := contractScope(api.RunOwner, contractOwner, currentGeneration)
	withoutRepos, previousIteration := current, current
	withoutRepos.Repos = nil
	previousIteration.Iteration--
	pending := contractScope(api.RunOwner, pendingOwner, currentGeneration)
	worktrees := []string{otherWorktree, currentWorktree}

	for _, c := range []struct {
		name              string
		scope             api.Scope
		workspace, turnID string
		turn              bool
		status            api.ViewStatus
		snapshot          string
		workspaces        []string
	}{
		{name: "no_repositories", scope: withoutRepos, status: api.ViewNoRepositories},
		{name: "claimed_baseline_without_trees", scope: contractScope(api.RunOwner, reservedOwner, currentGeneration), status: api.ViewUnavailable},
		{name: "captured_baseline_without_comparison", scope: pending, status: api.ViewPending},
		{name: "pending_baseline_provides_no_turn", scope: pending, turn: true, status: api.ViewUnavailable},
		{name: "default_worktree_for_node", scope: current, status: api.ViewReady, snapshot: currentSummary, workspaces: worktrees},
		{name: "summary_ignores_iteration", scope: previousIteration, status: api.ViewReady, snapshot: currentSummary, workspaces: worktrees},
		{name: "explicit_worktree", scope: current, workspace: otherWorktree, status: api.ViewReady, snapshot: otherSummary, workspaces: worktrees},
		{name: "historic_generation", scope: contractScope(api.RunOwner, contractOwner, previousGeneration), status: api.ViewReady, snapshot: historicSummary, workspaces: []string{previousWorktree}},
		{name: "other_kind_same_owner_id", scope: contractScope(api.SoloOwner, contractOwner, currentGeneration), status: api.ViewReady, snapshot: "summary-solo", workspaces: []string{currentWorktree}},
		{name: "other_owner", scope: contractScope(api.RunOwner, otherOwner, currentGeneration), status: api.ViewReady, snapshot: "summary-other-owner", workspaces: []string{currentWorktree}},
		{name: "latest_turn_for_node_and_iteration", scope: current, turn: true, status: api.ViewReady, snapshot: currentTurn},
		{name: "explicit_turn_across_worktrees", scope: current, turn: true, turnID: "first-turn", status: api.ViewReady, snapshot: previousTurn},
		{name: "turn_restricted_to_worktree", scope: current, workspace: currentWorktree, turn: true, turnID: "first-turn", status: api.ViewUnavailable},
		{name: "previous_iteration_turn", scope: previousIteration, turn: true, turnID: "next-turn", status: api.ViewReady, snapshot: previousRunTurn},
	} {
		t.Run(c.name, func(t *testing.T) {
			view, err := r.List(t.Context(), c.scope, c.workspace, c.turnID, c.turn)
			if err != nil || view.Status != c.status {
				t.Fatalf("List status = %q, %v, want %q", view.Status, err, c.status)
			}
			if c.snapshot == "" {
				if view.Snapshot != nil {
					t.Fatalf("unexpected snapshot: %+v", view.Snapshot)
				}
			} else if view.Snapshot == nil || view.Snapshot.ID != c.snapshot {
				t.Fatalf("List snapshot = %+v, want %q", view.Snapshot, c.snapshot)
			}
			if view.Snapshot != nil && c.turn && !view.Snapshot.Interrupted {
				t.Error("turn lost its interrupted flag")
			}
			workspaces := make([]string, 0, len(view.Workspaces))
			for _, workspace := range view.Workspaces {
				workspaces = append(workspaces, workspace.ID)
			}
			if !slices.Equal(workspaces, c.workspaces) {
				t.Errorf("List workspaces = %v, want %v", workspaces, c.workspaces)
			}
		})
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
	scope := contractScope(api.RunOwner, contractOwner, currentGeneration)
	view, err := r.List(t.Context(), scope, "", "", false)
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
		{"empty_patch_absent_before_and_present_after", api.RunOwner, contractOwner, currentSummary, changedFile, &file},
		{"metadata_without_a_content_row", api.RunOwner, contractOwner, currentSummary, metadataFile, &empty},
		{"historic_file_remains_addressable", api.RunOwner, contractOwner, historicSummary, changedFile, &file},
		{"missing_snapshot", api.RunOwner, contractOwner, "missing", changedFile, nil},
		{"wrong_owner", api.RunOwner, otherOwner, currentSummary, changedFile, nil},
		{"wrong_kind", api.SoloOwner, contractOwner, currentSummary, changedFile, nil},
		{"file_in_other_snapshot", api.RunOwner, contractOwner, olderSummary, changedFile, nil},
		{"missing_content_row", api.RunOwner, contractOwner, currentSummary, missingBodyFile, nil},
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
