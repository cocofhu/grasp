package projects_test

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestColdRestoreWorkspaceModes(t *testing.T) {
	ctx := t.Context()
	db, err := databasetest.OpenWithFiles(config.DatabaseConfig{
		Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t),
	}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	f := newFixtureWithDB(t, db, "web")
	write(t, f.path("", "web", "marker"), "shared")
	copySpace := f.create(api.SpaceInput{Name: "copy", SourceSpaceID: f.root.DefaultSpaceID, Isolated: true})
	tree := f.create(api.SpaceInput{Name: "topic", Branch: "topic"})
	if !copySpace.Ready || !tree.Ready || f.git(f.path(copySpace.ID, "web"), "status", "--porcelain") != "" {
		t.Fatalf("copy=%+v, worktree=%+v", copySpace, tree)
	}
	original := f.workspace
	peer := projects.New(db, f.repositories, f.acquire, nil)
	defer peer.Stop()
	restoreWithLateWriter(t, f, peer, copySpace, tree)
	for id, want := range map[string]string{f.root.DefaultSpaceID: "shared", copySpace.ID: "copy", tree.ID: "worktree"} {
		loc, err := peer.Resolve(ctx, "alice", f.root.ID, id)
		if err != nil || !loc.Ready {
			t.Fatalf("resolve %s: %+v %v", want, loc, err)
		}
		marker := filepath.Join("web", "marker")
		if read(t, filepath.Join(workspaceapi.GuestDir(f.workspace, loc.Dir), marker)) != want {
			t.Fatalf("wrong restored directory for %s", want)
		}
		write(t, filepath.Join(workspaceapi.GuestDir(f.workspace, loc.Dir), marker), "continued "+want)
		if read(t, f.path(id, "web", "marker")) != "continued "+want || read(t, filepath.Join(workspaceapi.GuestDir(original, loc.Dir), marker)) != want {
			t.Fatalf("lost peer edit or changed original %s", want)
		}
	}
	if got := f.git(f.path(tree.ID, "web"), "branch", "--show-current"); got != "topic" {
		t.Fatal(got)
	}
	checkWorkspaceModes(t, f, copySpace, tree)
}

// Keep the old client and its directory alive across the handoff. Setup
// starts in a linked checkout and can also edit the shared project root.
func restoreWithLateWriter(t *testing.T, f *fixture, peer *projects.Service, isolated, tree api.Space) {
	t.Helper()
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	leases := sandboxrecords.NewRecords(f.db)
	row := &sandboxrecord.Resident{Name: f.root.ID, ProjectOwner: "alice", ProjectID: f.root.ID, Status: sandboxstate.SandboxStatusRunning}
	must(leases.InsertAdmitted(ctx, row))
	must(leases.AcquireWorkspace(ctx, row.ID, "old", false, time.Hour))
	check := func(ctx context.Context) error { return leases.CheckWorkspace(ctx, row.ID, "old") }
	old := f.sb.WithWorktreeLease(ctx, check)
	member := tree.Repos[0]
	checkout := worktree.Tree{SpaceID: tree.ID, RepoDir: member.RepoDirName, Branch: member.Branch,
		BaseSHA: member.BaseSHA, URL: f.repositories[member.RepositoryID].RepoURL}
	targets := map[string]string{
		"shared":   `"$GRASP_REPO_ROOT/marker"`,
		"copy":     `"` + f.path(isolated.ID, "web", "marker") + `"`,
		"worktree": "marker",
	}
	attempt := func(prefix string, want error) {
		t.Helper()
		for label, path := range targets {
			result, err := old.RunWorktreeSetup(ctx, checkout, "printf %s "+prefix+label+" > "+path)
			if !errors.Is(err, want) || result.Failed {
				t.Fatalf("%s write: got %v (%s), want %v", label, err, result.Log, want)
			}
		}
	}
	attempt("", nil)
	must(leases.ReleaseWorkspace(ctx, row.ID, "old"))
	must(leases.AcquireWorkspace(ctx, row.ID, "restore", true, time.Hour))
	must(f.service.Validate(ctx, "alice", f.root.ID, f.sb.WorktreePreflight()))
	restoreFromS3(t, f, []string{f.root.DefaultSpaceID, isolated.ID, tree.ID})
	must(peer.Validate(ctx, "alice", f.root.ID, f.sb))
	must(leases.ReleaseWorkspace(ctx, row.ID, "restore"))
	must(leases.AcquireWorkspace(ctx, row.ID, "current", false, time.Hour))
	lost := check(ctx)
	if lost == nil {
		t.Fatal("old workspace lease survived restore")
	}
	attempt("late-", lost)
	must(leases.CheckWorkspace(ctx, row.ID, "current"))
}

func checkWorkspaceModes(t *testing.T, f *fixture, isolated, tree api.Space) {
	t.Helper()
	for _, change := range []struct {
		space api.Space
		kind  workspaceapi.WorkspaceKind
	}{
		{isolated, workspaceapi.WorkspaceDefault}, {tree, workspaceapi.WorkspaceIsolated},
		{f.root.Spaces[0], workspaceapi.WorkspaceIsolated},
	} {
		setKind := func(kind workspaceapi.WorkspaceKind) {
			t.Helper()
			if err := f.db.Model(&store.TaskSpace{}).Where("id = ?", change.space.ID).UpdateColumn("kind", kind).Error; err != nil {
				t.Fatal(err)
			}
		}
		setKind(change.kind)
		if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err == nil {
			t.Errorf("accepted %s as %s", change.space.Name, change.kind)
		}
		setKind(change.space.Kind)
	}
	meta := f.git(f.path(isolated.ID, "web"), "rev-parse", "--absolute-git-dir")
	if err := os.Remove(filepath.Join(meta, "grasp.json")); err != nil {
		t.Fatal(err)
	}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb.WorktreePreflight()); err == nil {
		t.Error("accepted missing checkout receipt")
	}
}

func restoreFromS3(t *testing.T, f *fixture, spaces []string) {
	t.Helper()
	ctx := t.Context()
	cfg := databasetest.S3Config(os.Getenv("GRASP_TEST_S3"))
	if cfg.Endpoint == "" {
		cfg = databasetest.S3Server(t)
	}
	bucket, err := objectstore.NewS3(cfg, 0)
	if err != nil {
		t.Fatal(err)
	}
	reset := f.commands.Set(func(ctx context.Context, command string, input io.Reader) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "bash", "-c", command)
		cmd.Stdin = input
		return cmd.CombinedOutput()
	})
	defer reset()
	archive, err := f.sb.ArchiveWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = archive.Close() }()
	key := f.root.ID + "/workspace.tar.gz"
	defer func() {
		if err := bucket.Delete(ctx, key); err != nil {
			t.Error(err)
		}
	}()
	obj, err := bucket.Put(ctx, key, archive)
	if err != nil {
		t.Fatal(err)
	}
	f.workspace = filepath.Join(t.TempDir(), "workspace")
	f.sb = &gateway.Sandbox{Executor: f.commands.Run, WorkspaceDir: f.workspace}
	restore := func(limit int64) error {
		t.Helper()
		saved, err := bucket.Open(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = saved.Close() }()
		return f.sb.RestoreWorkspace(ctx, key, io.LimitReader(saved, limit))
	}
	if err := restore(obj.Size * 2 / 3); err == nil {
		t.Fatal("accepted truncated project archive")
	}
	if entries, err := os.ReadDir(f.workspace); err != nil || len(entries) != 0 {
		t.Fatal("failed recovery left checkout contents", entries, err)
	}
	if err := restore(obj.Size); err != nil {
		t.Fatal(err)
	}
	for _, id := range spaces {
		write(t, f.path(id, "web", "after-restore"), id)
	}
	if err := restore(obj.Size); err != nil {
		t.Fatal(err)
	}
	for _, id := range spaces {
		if read(t, f.path(id, "web", "after-restore")) != id {
			t.Fatal("repeat restore lost a user edit", id)
		}
	}
}
