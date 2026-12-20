package projects_test

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/projects/api"
)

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
	ref := filepath.Join(f.workspace, "web", ".git", "refs", "heads", branch)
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
	// Use the production archive and restore commands at the same absolute path.
	func() {
		reset := gateway.SetExecHook(func(ctx context.Context, _ string, _ int, cmd string, stdin io.Reader) ([]byte, error) {
			p := exec.CommandContext(ctx, "bash", "-c", cmd)
			p.Stdin = stdin
			return p.CombinedOutput()
		})
		defer reset()
		archive, err := f.sb.ArchiveWorkspace(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer archive.Close()
		if err := os.Rename(f.workspace, filepath.Join(t.TempDir(), "original")); err != nil {
			t.Fatal(err)
		}
		if err := f.sb.RestoreWorkspace(ctx, "snapshot", archive); err != nil {
			t.Fatal(err)
		}
	}()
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
