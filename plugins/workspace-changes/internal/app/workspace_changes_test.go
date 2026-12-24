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
	"time"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestWorkspaceTreesPreserveIndexAndPreview(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required by the sandbox image")
	}
	root := t.TempDir()
	repo := filepath.Join(root, "review")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		result, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, result)
		}
		return strings.TrimSpace(string(result))
	}
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, path), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Unix(1_700_000_000, 0)
	setMtime := func(path string) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(repo, path), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	seedWorkspaceHistory(git, write, setMtime)
	initial := git("rev-parse", "HEAD")
	defer gateway.SetExecHook(func(ctx context.Context, _ string, _ int, _ string, stdin io.Reader) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "python3", "-")
		cmd.Stdin = stdin
		return cmd.CombinedOutput()
	})()
	sb := &WorkspaceGit{Guest: &gateway.Sandbox{WorkspaceDir: root}}
	capture := func() worktree.Snapshot {
		t.Helper()
		idx := filepath.Join(repo, ".git", "index")
		before, err := os.ReadFile(idx)
		if err != nil {
			t.Fatal(err)
		}
		trees, err := sb.CaptureWorkspaceTrees(ctx, []worktree.Query{{Directory: "review"}})
		if err != nil || trees[0].Unavailable || trees[0].Ref == "" {
			t.Fatalf("capture: %+v %v", trees, err)
		}
		after, err := os.ReadFile(idx)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("real Git index was modified")
		}
		return trees[0]
	}
	base := capture()
	if base.Ref != initial || base.Branch != "main" {
		t.Fatalf("clean baseline not portable: %+v", base)
	}
	write("README.md", "# Start\n\nBefore this turn.\n")
	write("tracked.scratch", "forced tracked file\n")
	git("add", "-f", "tracked.scratch")
	turn := capture()
	git("update-index", "--assume-unchanged", "--", "tab\tline\n.txt")
	write("README.md", "# Review\n\nBefore this turn.\nOne new line.\n")
	git("commit", "-m", "during turn", "--", "README.md")
	if err := os.Rename(filepath.Join(repo, "old file.txt"), filepath.Join(repo, "新名字.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repo, "removed.md")); err != nil {
		t.Fatal(err)
	}
	write("untracked.txt", "new file\n")
	write("ignored.scratch", "excluded\n")
	write("image.bin", "\x00\x01")
	write("00-large.txt", strings.Repeat("b", 512*1024+1))
	write("tab\tline\n.txt", "new\n")
	const nested = "drafts/experiment [v1]"
	if err := os.MkdirAll(filepath.Join(repo, nested), 0o700); err != nil {
		t.Fatal(err)
	}
	git("-C", nested, "init", "-b", "main")
	write(nested+"/draft.txt", "Uncommitted nested repository\n")
	// The unchanged size and mtime match the cached entries. Git relies on
	// the index's own timestamp to recheck the file contents in this case.
	setMtime("00-large.txt")
	setMtime("tab\tline\n.txt")
	setMtime(".git/index")
	end := capture()
	write("README.md", "# Later edit\n")
	reports, err := sb.CompareWorkspaceTrees(ctx, []worktree.Query{
		{Directory: "review", From: base.Ref, To: end.Ref},
		{Directory: "review", From: turn.Ref, To: end.Ref},
		{Directory: "..", From: turn.Ref, To: end.Ref},
	})
	if err != nil || reports[0].Unavailable || reports[1].Unavailable || !reports[2].Unavailable {
		t.Fatalf("comparison %v, error %v", reports, err)
	}
	if reports[0].FileCount != 8 || reports[1].FileCount != 7 || reports[0].Added-reports[1].Added != 3 {
		t.Fatalf("incorrect cumulative and turn counts: %+v", reports)
	}
	checkTurnFileDiffs(t, reports[1].Files)
	checkFileDirectorySwaps(t, sb, repo, capture, write)
	checkRenamedDirectories(t, sb, repo, capture, write)
}

func checkFileDirectorySwaps(t *testing.T, sb *WorkspaceGit, repo string, capture func() worktree.Snapshot, write func(string, string)) {
	t.Helper()
	ctx := t.Context()
	write("node", "file contents")
	file := capture()
	if err := os.Remove(filepath.Join(repo, "node")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, "node"), 0700); err != nil {
		t.Fatal(err)
	}
	write("node/child.txt", "child contents")
	dir := capture()
	swaps, err := sb.CompareWorkspaceTrees(ctx, []worktree.Query{
		{Directory: "review", From: file.Ref, To: dir.Ref},
		{Directory: "review", From: dir.Ref, To: file.Ref},
	})
	if err != nil || len(swaps) != 2 {
		t.Fatalf("compare swaps: %v %v", swaps, err)
	}
	for _, swap := range swaps {
		if len(swap.Files) != 2 {
			t.Fatalf("missing swapped files: %+v", swap)
		}
		for _, f := range swap.Files {
			if f.Patch == nil || bytes.Count(*f.Patch, []byte("diff --git ")) != 1 || (f.Path == "node" && bytes.Contains(*f.Patch, []byte("child.txt"))) {
				t.Fatalf("incorrect single-file patch: %+v", f)
			}
		}
	}
}

func checkRenamedDirectories(t *testing.T, sb *WorkspaceGit, repo string, capture func() worktree.Snapshot, write func(string, string)) {
	t.Helper()
	const old = "entry [v1]"
	const moved = "entry *"
	write(old, "original file\n")
	file := capture()
	if err := os.Rename(filepath.Join(repo, old), filepath.Join(repo, moved)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, old), 0700); err != nil {
		t.Fatal(err)
	}
	write(old+"/child.txt", "different child\n")
	dir := capture()
	// Both paths now swap file and directory. Filtering only by rename
	// status would still include the child's own rename in the parent.
	if err := os.Rename(filepath.Join(repo, moved), filepath.Join(repo, "temp")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(repo, old), filepath.Join(repo, moved)); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(repo, "temp"), filepath.Join(repo, old)); err != nil {
		t.Fatal(err)
	}
	swapped := capture()
	reports, err := sb.CompareWorkspaceTrees(t.Context(), []worktree.Query{
		{Directory: "review", From: file.Ref, To: dir.Ref},
		{Directory: "review", From: dir.Ref, To: file.Ref},
		{Directory: "review", From: dir.Ref, To: swapped.Ref},
		{Directory: "review", From: swapped.Ref, To: dir.Ref},
	})
	if err != nil || len(reports) != 4 {
		t.Fatalf("compare renamed paths: %v %v", reports, err)
	}
	for _, report := range reports {
		if len(report.Files) != 2 {
			t.Fatalf("missing changes: %+v", report)
		}
		for _, f := range report.Files {
			if f.Patch == nil || bytes.Count(*f.Patch, []byte("diff --git ")) != 1 {
				t.Fatalf("incorrect single-file patch: %+v", f)
			}
			if f.Path == old || f.Path == moved {
				if f.Status != "R" || bytes.Contains(*f.Patch, []byte("child.txt")) {
					t.Fatalf("mixed rename patch: %s", *f.Patch)
				}
			}
		}
	}
}

func seedWorkspaceHistory(git func(...string) string, write func(string, string), setMtime func(string)) {
	git("init", "-b", "main")
	git("config", "user.email", "test@example.invalid")
	git("config", "user.name", "Review Fixture")
	git("config", "core.trustctime", "false")
	write(".gitignore", "*.scratch\n")
	write("README.md", "# Start\n")
	write("old file.txt", "same content\n")
	write("removed.md", "# Removed\n")
	write("00-large.txt", strings.Repeat("a", 512*1024+1))
	write("tab\tline\n.txt", "old\n")
	setMtime("00-large.txt")
	setMtime("tab\tline\n.txt")
	git("add", ".")
	git("commit", "-m", "base")
}

func checkTurnFileDiffs(t *testing.T, diffs []worktree.FileDiff) {
	t.Helper()
	files := map[string]worktree.FileDiff{}
	for _, file := range diffs {
		files[file.Path] = file
	}
	if readme := files["README.md"]; readme.After == nil || readme.Patch == nil ||
		strings.Contains(string(*readme.After), "Later edit") || !strings.Contains(string(*readme.After), "One new line.") {
		t.Fatalf("inconsistent preview: %+v", readme)
	}
	if removed := files["removed.md"]; removed.Before == nil || string(*removed.Before) != "# Removed\n" || removed.After != nil {
		t.Fatalf("missing deleted file version: %+v", removed)
	}
	if rename := files["新名字.txt"]; rename.Status != "R" || rename.PreviousPath != "old file.txt" || rename.Added == nil || *rename.Added != 0 {
		t.Fatalf("rename not preserved: %+v", rename)
	}
	if binary := files["image.bin"]; binary.Added != nil || binary.After != nil {
		t.Fatalf("binary file advertised a line count/preview: %+v", binary)
	}
	if large := files["00-large.txt"]; large.Added == nil || *large.Added != 1 || large.Patch != nil || large.After != nil || large.Before != nil {
		t.Fatalf("oversized file missing its metadata or included an oversized payload: %+v", large)
	}
	if unusual := files["tab\tline\n.txt"]; unusual.Before == nil || unusual.After == nil || string(*unusual.Before) != "old\n" || string(*unusual.After) != "new\n" {
		t.Fatalf("could not read filename containing separators: %+v", unusual)
	}
}

func TestCaptureManualAndSparseSkipWorktree(t *testing.T) {
	git, root := localWorkspaceGit(t), t.TempDir()
	git(root, "init", "-b", "main", "web")
	repo := filepath.Join(root, "web")
	if err := os.Mkdir(filepath.Join(repo, "omitted"), 0700); err != nil {
		t.Fatal(err)
	}
	note := "omitted/note"
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("regular", "base")
	write(note, "original")
	git(repo, "add", ".")
	git(repo, "commit", "-m", "initial")
	sb := &WorkspaceGit{Guest: &gateway.Sandbox{WorkspaceDir: root}}
	check := func(want string) {
		t.Helper()
		index := filepath.Join(repo, ".git", "index")
		before, err := os.ReadFile(index)
		if err != nil {
			t.Fatal(err)
		}
		trees, err := sb.CaptureWorkspaceTrees(t.Context(), []worktree.Query{{Directory: "web"}})
		if err != nil || len(trees) != 1 || trees[0].Unavailable || git(repo, "show", trees[0].Ref+":"+note) != want {
			t.Fatalf("expected %q in captured tree: %+v %v", want, trees, err)
		}
		after, err := os.ReadFile(index)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("capturing changed the live index: %v", err)
		}
	}
	git(repo, "update-index", "--skip-worktree", note)
	write(note, "edited")
	check("edited")
	git(repo, "update-index", "--assume-unchanged", note)
	check("edited")
	git(repo, "update-index", "--no-assume-unchanged", note)
	git(repo, "update-index", "--no-skip-worktree", note)
	git(repo, "restore", note)
	git(repo, "sparse-checkout", "init", "--cone")
	git(repo, "sparse-checkout", "set", "selected")
	if _, err := os.Stat(filepath.Join(repo, note)); !os.IsNotExist(err) {
		t.Fatalf("expected sparse path to be absent: %v", err)
	}
	write("regular", "edited")
	check("original")
}
