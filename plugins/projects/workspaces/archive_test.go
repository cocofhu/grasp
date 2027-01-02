package projects_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestPreflightRequiresRecoverableWorktrees(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "work"})
	dir := f.path(child.ID, "web")
	preflight := func() error {
		return f.service.Validate(t.Context(), "alice", f.root.ID, f.sb.WorktreePreflight())
	}
	draft := filepath.Join(dir, "price.txt")
	write(t, draft, "in progress")
	f.git(dir, "switch", "-c", "experiment")
	checkBlocked := func(wantBranch string) {
		t.Helper()
		var problem *apperr.Error
		err := preflight()
		if !errors.As(err, &problem) || problem.Status != http.StatusConflict || problem.Code != projectscodes.SandboxCheckoutMismatch ||
			problem.Params["path"] != ".grasp-spaces/"+child.ID+"/web" {
			t.Fatalf("missing checkout repair information: %+v", err)
		}
		if f.git(dir, "branch", "--show-current") != wantBranch {
			t.Fatal("preflight changed the checkout")
		}
	}
	if err := preflight(); err != nil || f.git(dir, "branch", "--show-current") != "experiment" {
		t.Fatalf("preflight must preserve a switched branch: %v", err)
	}
	f.git(dir, "switch", "--detach", "HEAD")
	checkBlocked("")
	f.git(dir, "switch", child.Repos[0].Branch)
	if err := preflight(); err != nil || read(t, draft) != "in progress" {
		t.Fatalf("a recoverable local edit must survive: %v", err)
	}
}

func TestColdRestorePreservesGitRefsMatchingCacheNames(t *testing.T) {
	for _, branch := range []string{"fix/ordinary", "fix/node_modules", "__pycache__/feature"} {
		t.Run(branch, func(t *testing.T) {
			restoreBranch(t, branch)
		})
	}
}

func restoreBranch(t *testing.T, branch string) {
	ctx := t.Context()
	f := newFixture(t, "web", "api")
	child := f.create(api.SpaceInput{Name: "Feature", Repos: []api.Pick{{RepositoryID: "web", Branch: branch}, {RepositoryID: "api"}}})
	if !child.Ready {
		t.Fatalf("setup failed: %+v", child)
	}
	want := f.commit(child.ID, "web", "150")
	if err := f.service.Validate(ctx, "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	ref := filepath.Join(f.source(), "web", ".git", "refs", "heads", branch)
	if _, err := os.Stat(ref); err != nil {
		t.Fatal(err)
	}
	repo := f.path(child.ID, "web")
	cache := filepath.Join(repo, "node_modules")
	if err := os.Mkdir(cache, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cache, "dependency"), "regenerated")
	regular := filepath.Join(repo, ".cache")
	write(t, regular, "a file")
	unusual := filepath.Join(repo, "-name with\nnewline")
	write(t, unusual, "local")
	coldRestoreProject(t, f)
	if _, err := os.Stat(ref); err != nil {
		t.Errorf("missing branch ref for %s: %v", want, err)
	}
	if err := f.service.Validate(ctx, "alice", f.root.ID, f.sb); err != nil {
		t.Fatalf("cold restore validation: %v", err)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("dependency directory restored: %v", err)
	}
	if read(t, regular) != "a file" || read(t, unusual) != "local" {
		t.Fatal("workspace file changed")
	}
	if got := f.git(f.path(child.ID, "web"), "rev-parse", "HEAD"); got != want {
		t.Errorf("restored commit %s, want %s", got, want)
	}
}

// Use the production archive and restore commands at the same absolute path.
func coldRestoreProject(t *testing.T, f *fixture) {
	t.Helper()
	coldRestoreProjectTo(t, f, f.workspace)
}

func coldRestoreProjectTo(t *testing.T, f *fixture, restored string) {
	t.Helper()
	ctx := t.Context()
	reset := f.commands.Set(func(ctx context.Context, cmd string, stdin io.Reader) ([]byte, error) {
		p := exec.CommandContext(ctx, "bash", "-c", cmd)
		p.Stdin = stdin
		return p.CombinedOutput()
	})
	defer reset()
	archive, err := f.sb.ArchiveWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = archive.Close() }()
	if restored == f.workspace {
		if err := os.Rename(f.source(), filepath.Join(t.TempDir(), "original")); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(f.workspace, filepath.Join(t.TempDir(), "original")); err != nil {
			t.Fatal(err)
		}
	} else {
		f.workspace = restored
		f.sb = &gateway.Sandbox{Executor: f.commands.Run, WorkspaceDir: restored}
	}
	if err := f.sb.RestoreWorkspace(ctx, "snapshot", archive); err != nil {
		t.Fatal(err)
	}
}

func TestColdRestorePreservesRepositoriesMatchingCacheNames(t *testing.T) {
	for _, dir := range gateway.WorkspaceArchiveExcludes {
		t.Run(dir, func(t *testing.T) {
			f := newFixture(t, "web")
			f.repositories["extra"].RepoDirName = dir
			child := f.create(api.SpaceInput{Name: "Checkout", Repos: []api.Pick{{RepositoryID: "web"}, {RepositoryID: "extra"}}})
			if !child.Ready {
				t.Fatalf("setup failed: %+v", child)
			}
			local := f.path(child.ID, dir, "unpublished.txt")
			write(t, local, "unpublished")
			cache := f.path(child.ID, dir, "node_modules")
			if err := os.Mkdir(cache, 0700); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(cache, "dependency"), "regenerated")
			if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
				t.Fatal("before archive", err)
			}
			coldRestoreProject(t, f)
			if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
				t.Fatal("restored project failed validation:", err)
			}
			if _, err := os.Stat(filepath.Join(f.source(), dir, ".git")); err != nil {
				t.Fatal(err)
			}
			if read(t, local) != "unpublished" {
				t.Fatal("lost worktree edits")
			}
			if _, err := os.Stat(cache); !os.IsNotExist(err) {
				t.Fatalf("dependency restored: %v", err)
			}
		})
	}
}

func TestColdRestorePreservesTrackedFilesInDependencyDirectories(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Feature", Repos: []api.Pick{{RepositoryID: "web", Branch: "feature"}}})
	for _, dir := range []string{filepath.Join(f.source(), "web"), f.path(child.ID, "web")} {
		cache := filepath.Join(dir, "testdata", "node_modules", "pkg")
		if err := os.MkdirAll(cache, 0700); err != nil {
			t.Fatal(err)
		}
		modified, removed := filepath.Join(cache, "index\nfile.js"), filepath.Join(cache, "removed.js")
		write(t, modified, "original")
		write(t, removed, "will be deleted")
		f.git(dir, "add", "-f", modified, removed)
		f.git(dir, "commit", "-m", "tracked fixtures")
		write(t, modified, "unstaged change")
		write(t, filepath.Join(cache, "untracked"), "regenerated")
		if err := os.Remove(removed); err != nil {
			t.Fatal(err)
		}
	}
	coldRestoreProject(t, f)
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Join(f.source(), "web"), f.path(child.ID, "web")} {
		cache := filepath.Join(dir, "testdata", "node_modules", "pkg")
		if got := read(t, filepath.Join(cache, "index\nfile.js")); got != "unstaged change" {
			t.Fatalf("tracked contents after recovery: %q", got)
		}
		for _, name := range []string{"removed.js", "untracked"} {
			if _, err := os.Stat(filepath.Join(cache, name)); !os.IsNotExist(err) {
				t.Fatalf("unexpected %s after recovery: %v", name, err)
			}
		}
	}
}
