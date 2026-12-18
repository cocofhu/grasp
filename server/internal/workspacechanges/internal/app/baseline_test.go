package app

import (
	"bytes"
	"context"

	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/store"
)

func TestSpaceBaselineSurvivesIndependentClone(t *testing.T) {
	for _, tool := range []string{"git", "python3", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required by the sandbox", tool)
		}
	}
	ctx := t.Context()
	env := append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(dir, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const repoName = "仓库 [test]"
	remote, seed, first, second := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	git(remote, "init", "--bare", "-b", "main")
	git(seed, "init", "-b", "main")
	git(seed, "config", "user.name", "Baseline fixture")
	git(seed, "config", "user.email", "fixture@example.invalid")
	write(seed, "original run checkout\n")
	git(seed, "add", "README.md")
	git(seed, "commit", "-m", "baseline")
	firstHead := git(seed, "rev-parse", "HEAD")
	git(seed, "push", remote, "HEAD:refs/heads/main")
	git(first, "clone", "--no-local", remote, repoName)
	defer sandbox.SetExecHook(func(ctx context.Context, _ string, _ int, command string, stdin io.Reader) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Env, cmd.Stdin = env, stdin
		return cmd.CombinedOutput()
	})()

	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "review.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	scope := api.Scope{Kind: api.SpaceOwner, OwnerID: "run-baseline", Workspace: "workspace",
		Repos: []api.Repo{{RepoDirName: repoName}}}
	service := New(db, 0, testOwners(db))
	service.Initialize(ctx, &sandbox.Sandbox{WorkspaceDir: first}, scope)
	var baseline store.WorkspaceChangeBaseline
	if err := service.scoped(db, scope).Take(&baseline).Error; err != nil {
		t.Fatal(err)
	}
	tree := baseline.Trees[repoName]
	if tree.Head != firstHead || tree.Ref == firstHead || tree.Pack == "" || baseline.ArchiveID == "" {
		t.Fatalf("initial tree not archived: %+v", tree)
	}

	git(seed, "checkout", "--orphan", "replacement")
	write(seed, "unrelated remote checkout\n")
	git(seed, "add", "README.md")
	git(seed, "commit", "-m", "replacement")
	git(seed, "push", "--force", remote, "HEAD:refs/heads/main")
	git(second, "clone", "--no-local", remote, repoName)
	for _, folder := range []string{remote, first, seed} {
		if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
	}
	check := exec.CommandContext(ctx, "git", "-C", filepath.Join(second, repoName), "cat-file", "-e", tree.Ref)
	check.Env = env
	if err := check.Run(); err == nil {
		t.Fatal("new clone unexpectedly contains the original tree")
	}
	scope.SessionID = "second-chat"
	sb := &sandbox.Sandbox{WorkspaceDir: second}
	service.Initialize(ctx, sb, scope)

	repo := filepath.Join(second, repoName)
	indexPath := filepath.Join(repo, ".git", "index")
	indexBefore, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	write(repo, "new work from the second sandbox\n")
	archived, err := service.record(ctx, sb, scope)
	if err != nil || archived == nil {
		t.Fatalf("cumulative archive: %+v (%v)", archived, err)
	}
	if repo := archived.Repos[0]; repo.BaseSHA != firstHead || repo.From != tree.Ref || repo.FileCount != 1 {
		t.Fatalf("comparison used the wrong tree: %+v", repo)
	}
	snap := snapshotView(archived)
	file, err := service.File(ctx, scope.Kind, scope.OwnerID, snap.ID, snap.Repos[0].Files[0].ID)
	if err != nil || file.Before == nil || file.After == nil || *file.Before != "original run checkout\n" || *file.After != "new work from the second sandbox\n" {
		t.Fatalf("incorrect archive %+v (%v)", file, err)
	}
	if indexAfter, err := os.ReadFile(indexPath); err != nil || !bytes.Equal(indexBefore, indexAfter) {
		t.Fatalf("restoring the baseline changed the real index: %v", err)
	}
}
