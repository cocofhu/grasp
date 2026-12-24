package projects_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

func TestFailedCheckoutDoesNotReserveBranches(t *testing.T) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	write(t, filepath.Join(base, ".gitattributes"), "price.txt filter=demo\n")
	f.git(base, "add", ".gitattributes")
	f.git(base, "commit", "-m", "use required filter")
	f.git(base, "config", "filter.demo.required", "true")
	f.git(base, "config", "filter.demo.clean", "cat")
	f.git(base, "config", "filter.demo.smudge", "false")
	explicit := f.create(api.SpaceInput{Name: "Named", Branch: "explicit"})
	if explicit.Ready || explicit.Repos[0].Error != "gitFailed" {
		t.Fatalf("expected filter failure: %+v", explicit)
	}
	child := f.create(api.SpaceInput{Name: "Topic"})
	refs := strings.Fields(f.git(base, "for-each-ref", "--format=%(refname)", "refs/heads/"))
	if child.Ready || len(refs) != 1 || child.Repos[0].Error != "gitFailed" {
		t.Errorf("checkout ready=%v, error=%q, left %d extra branch refs", child.Ready, child.Repos[0].Error, len(refs)-1)
	}
	f.git(base, "config", "filter.demo.smudge", "cat")
	for id, branch := range map[string]string{child.ID: "topic", explicit.ID: "explicit"} {
		sp, err := f.service.Retry(t.Context(), "alice", f.root.ID, id, api.RetryInput{})
		if err != nil || !sp.Ready || sp.Repos[0].Branch != branch {
			t.Errorf("retry after repairing filter: %+v, %v", sp.Repos, err)
		}
	}
}

func TestFailedWorktreeMoveReleasesOnlyTheStagedBranch(t *testing.T) {
	for _, tc := range []struct{ name, branch, want string }{
		{"explicit", "topic", "topic"},
		{"automatic", "", "topic"},
		{"collision", "", "topic-2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "web")
			base := f.path("", "web")
			if tc.name == "collision" {
				f.git(base, "branch", "topic")
			}
			refs := func() string { return f.git(base, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads/") }
			before := refs()
			interceptGit(t, `if [ "$5" = worktree ] && [ "$6" = move ] && [ "$BLOCK_MOVE" = yes ]; then exit 1; fi`)
			t.Setenv("BLOCK_MOVE", "yes")
			child := f.create(api.SpaceInput{Name: "Topic", Branch: tc.branch})
			if child.Ready || child.Repos[0].Error != "gitFailed" {
				t.Fatalf("expected failed move, got %+v", child)
			}
			if after := refs(); after != before || strings.Count(f.git(base, "worktree", "list", "--porcelain"), "worktree ") != 1 {
				t.Errorf("staging leaked or changed refs: before %q, after %q", before, after)
			}
			t.Setenv("BLOCK_MOVE", "no")
			retry, err := f.service.Retry(t.Context(), "alice", f.root.ID, child.ID, api.RetryInput{})
			if err != nil || !retry.Ready || retry.Repos[0].Branch != tc.want {
				t.Fatalf("expected retry on %q, got %+v, %v", tc.want, retry, err)
			}
		})
	}
}

func TestFailedWorktreeMovePreservesConcurrentRefChange(t *testing.T) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	original := f.git(base, "rev-parse", "HEAD")
	f.commit("", "web", "111")
	t.Setenv("OTHER_TIP", original)
	interceptGit(t, `if [ "$5" = worktree ] && [ "$6" = move ]; then
    "$REAL_GIT" update-ref refs/heads/topic "$OTHER_TIP"
    exit 1
fi`)
	child := f.create(api.SpaceInput{Name: "Topic", Branch: "topic"})
	if child.Ready || child.Repos[0].Error != "gitFailed" || f.git(base, "rev-parse", "topic") != original {
		t.Fatal("checkout rollback changed the other writer's branch")
	}
	if got := f.git(base, "worktree", "list", "--porcelain"); strings.Count(got, "worktree ") != 1 {
		t.Fatalf("private worktree still registered: %s", got)
	}
}

func TestFailedWorktreeMovePreservesAnotherCheckout(t *testing.T) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	tip := f.git(base, "rev-parse", "HEAD")
	other := filepath.Join(t.TempDir(), "other")
	t.Setenv("OTHER_TREE", other)
	interceptGit(t, `if [ "$5" = worktree ] && [ "$6" = move ]; then
    "$REAL_GIT" worktree add --quiet --force "$OTHER_TREE" topic
    exit 1
fi`)
	child := f.create(api.SpaceInput{Name: "Topic", Branch: "topic"})
	if child.Ready || child.Repos[0].Error != "gitFailed" || f.git(other, "rev-parse", "HEAD") != tip ||
		f.git(other, "branch", "--show-current") != "topic" {
		t.Fatal("rollback detached another checkout or removed its branch")
	}
}

func TestRestoreDuringRebase(t *testing.T) {
	for _, backend := range []string{"merge", "apply"} {
		t.Run(backend, func(t *testing.T) { checkStoppedRebase(t, backend) })
	}
}

func checkStoppedRebase(t *testing.T, backend string) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Topic"})
	local := f.path(child.ID, "web")
	f.commit(child.ID, "web", "101")
	f.commit("", "web", "102")
	cmd := exec.CommandContext(t.Context(), "git", "rebase", "--"+backend, "main")
	cmd.Dir = local
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+f.config, "GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "CONFLICT") {
		t.Fatalf("expected a real rebase conflict: %s / %v", out, err)
	}
	pending := f.git(local, "rev-parse", "--verify", "REBASE_HEAD")
	preflight := func() error {
		return f.service.Validate(t.Context(), "alice", f.root.ID, f.sb.WorktreePreflight())
	}
	if err := preflight(); err != nil {
		t.Fatalf("preflight blocked a recoverable rebase: %v", err)
	}
	coldRestoreProject(t, f)
	if f.git(local, "rev-parse", "--verify", "REBASE_HEAD") != pending || f.git(local, "ls-files", "-u") == "" {
		t.Fatal("rebase was not preserved")
	}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Errorf("project-wide validation failed after restoring an intact rebase: %v", err)
	}
	if _, err := f.service.Review(t.Context(), "alice", f.root.ID, child.ID, api.ReviewInput{RepositoryID: "web", TargetID: f.root.DefaultSpaceID}); err == nil {
		t.Fatal("a detached rebase was accepted for merge review")
	}
	meta := f.git(local, "rev-parse", "--absolute-git-dir")
	headName := filepath.Join(meta, "rebase-"+backend, "head-name")
	original := read(t, headName)
	write(t, headName, "refs/heads/main\n")
	if preflight() == nil || f.service.Validate(t.Context(), "alice", f.root.ID, f.sb) == nil {
		t.Fatal("accepted rebase of another branch")
	}
	write(t, headName, original)
	origHead := filepath.Join(meta, "rebase-"+backend, "orig-head")
	tip := read(t, origHead)
	write(t, origHead, f.git(local, "rev-parse", "main")+"\n")
	if preflight() == nil || f.service.Validate(t.Context(), "alice", f.root.ID, f.sb) == nil {
		t.Fatal("accepted a rebase with a mismatched original commit")
	}
	write(t, origHead, tip)
	f.git(local, "rebase", "--abort")
	f.git(local, "switch", "--detach")
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err == nil {
		t.Fatal("unrelated detached HEAD passed validation")
	}
	f.git(local, "switch", "topic")
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
}

func TestSubmoduleDiffIsVisible(t *testing.T) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	dep := t.TempDir()
	f.git(dep, "init", "-b", "main")
	f.git(dep, "commit", "--allow-empty", "-m", "initial dependency")
	old := f.git(dep, "rev-parse", "HEAD")
	f.git(dep, "commit", "--allow-empty", "-m", "updated dependency")
	next := f.git(dep, "rev-parse", "HEAD")
	write(t, filepath.Join(base, ".gitmodules"), "[submodule \"lib\"]\n  path = lib\n  url = "+dep+"\n  ignore = all\n")
	f.git(base, "add", ".gitmodules")
	f.git(base, "update-index", "--add", "--cacheinfo", "160000,"+old+",lib")
	f.git(base, "commit", "-m", "baseline submodule")
	if err := os.Mkdir(filepath.Join(base, "lib"), 0700); err != nil {
		t.Fatal(err)
	}
	child := f.create(api.SpaceInput{Name: "Topic"})
	repo := f.path(child.ID, "web")
	f.git(repo, "update-index", "--cacheinfo", "160000,"+next+",lib")
	f.git(repo, "commit", "-m", "update dependency")

	if visible := f.git(repo, "diff", "--ignore-submodules=none", "main...HEAD", "--"); !strings.Contains(visible, next) {
		t.Fatalf("missing gitlink update: %s", visible)
	}
	r := f.review(child, "web")
	if !r.Mergeable || r.Truncated || !strings.Contains(r.Diff, old) || !strings.Contains(r.Diff, next) {
		t.Fatalf("review did not show both dependency commits: %+v", r)
	}
	if out := f.merge(child, r, 200); !out.Merged || f.git(base, "rev-parse", "HEAD:lib") != next {
		t.Fatalf("merge did not install the reviewed dependency: %+v", out)
	}
}

func TestAutomaticBranchHandlesConcurrentCreationAfterCheckout(t *testing.T) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	original := f.git(base, "rev-parse", "HEAD")
	next := f.commit("", "web", "111")
	t.Setenv("ORIGINAL_TIP", original)
	interceptGit(t, `if [ "$5" = switch ] && [ "$9" = topic ]; then
    "$REAL_GIT" branch topic "$ORIGINAL_TIP"
fi`)
	child := f.create(api.SpaceInput{Name: "Topic"})
	if !child.Ready || child.Repos[0].Branch != "topic-2" || f.git(base, "rev-parse", "topic") != original || f.git(base, "rev-parse", "topic-2") != next {
		t.Fatalf("checkout reused a concurrent branch: %+v", child)
	}
}

func TestDeleteWorkspaceRequiresEmptyUninitializedSubmodule(t *testing.T) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	dep := t.TempDir()
	f.git(dep, "init", "-b", "main")
	f.git(dep, "commit", "--allow-empty", "-m", "initial dependency")
	old := f.git(dep, "rev-parse", "HEAD")
	write(t, filepath.Join(base, ".gitmodules"), "[submodule \"lib\"]\n  path = lib\n  url = "+dep+"\n")
	f.git(base, "add", ".gitmodules")
	f.git(base, "update-index", "--add", "--cacheinfo", "160000,"+old+",lib")
	f.git(base, "commit", "-m", "add submodule")
	child := f.create(api.SpaceInput{Name: "Work"})
	repo := f.path(child.ID, "web")
	changes := f.git(repo, "status", "--porcelain", "--ignore-submodules=none", "--ignored")
	submodule := f.git(repo, "submodule", "status", "--", "lib")
	if !child.Ready || changes != "" || !strings.HasPrefix(submodule, "-") {
		t.Fatalf("expected a clean checkout with an uninitialized submodule, got ready=%v, changes=%q, submodule=%q", child.Ready, changes, submodule)
	}
	remove := func() error {
		_, err := f.service.DeleteSpace(t.Context(), "alice", f.root.ID, child.ID, api.DeleteInput{})
		return err
	}
	// Git status ignores local files in an uninitialized submodule. Keep
	// even ignored files, and require the directory to be empty on retry.
	draft := filepath.Join(repo, "lib", "draft")
	write(t, draft, "unsaved")
	status(t, remove(), 409)
	if got := read(t, draft); got != "unsaved" {
		t.Fatalf("lost draft: %q", got)
	}
	if err := os.Remove(draft); err != nil {
		t.Fatal(err)
	}
	if err := remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(repo); !os.IsNotExist(err) {
		t.Fatalf("removed checkout is still visible: %v", err)
	}

	initialized := f.create(api.SpaceInput{Name: "Initialized"})
	linked := f.path(initialized.ID, "web")
	f.git(linked, "-c", "protocol.file.allow=always", "submodule", "update", "--init", "--", "lib")
	_, err := f.service.DeleteSpace(t.Context(), "alice", f.root.ID, initialized.ID, api.DeleteInput{})
	status(t, err, 409)
	if got := f.git(filepath.Join(linked, "lib"), "rev-parse", "HEAD"); got != old {
		t.Fatalf("changed submodule: %s", got)
	}
}
