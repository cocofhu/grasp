package projects_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

func TestExcludedFirstCheckoutReleasesDirectory(t *testing.T) {
	for _, next := range []string{"publishedBranch", "differentRepository"} {
		t.Run(next, func(t *testing.T) {
			f := newFixture(t, "api")
			failed := f.create(api.SpaceInput{Name: "Group", Repos: []api.Pick{
				{RepositoryID: "api"}, {RepositoryID: "web", BaseRef: "later"},
			}})
			if failed.Ready || !failed.Repos[0].Ready || failed.Repos[1].Error != "missingBase" {
				t.Fatalf("expected a partial checkout: %+v", failed)
			}
			assertNoCheckout(t, f.path("", "web"))
			var ready api.Space
			request(t, f.router, "alice", "POST", f.spaces()+"/"+failed.ID+"/retry", api.RetryInput{Exclude: []string{"web"}}, 200, &ready)
			if !ready.Ready || len(ready.Repos) != 1 {
				t.Fatalf("exclude: %+v", ready)
			}
			if err := projects.NewRepositoryReferences(f.db).CheckRepositoryRemoval(t.Context(), "web", "alice"); err != nil {
				t.Fatal(err)
			}
			pick := api.Pick{RepositoryID: "web", BaseRef: "later"}
			if next == "differentRepository" {
				f.repositories["extra"].RepoDirName = "web"
				pick = api.Pick{RepositoryID: "extra"}
			} else {
				remote := f.git(f.workspace, "ls-remote", "--get-url", f.repositories["web"].RepoURL)
				f.git(remote, "branch", "later")
			}
			child := f.create(api.SpaceInput{Name: "Next", Repos: []api.Pick{pick}})
			if !child.Ready || f.git(f.path(child.ID, "web"), "config", "remote.origin.url") != f.repositories[pick.RepositoryID].RepoURL {
				t.Fatalf("directory could not be reused: %+v", child)
			}
			if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb.WorktreePreflight()); err != nil {
				t.Fatalf("published worktree links: %v", err)
			}
		})
	}
}

func assertNoCheckout(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("unexpected checkout at %s: %v", path, err)
	}
}

func TestFirstCheckoutRejectsBranchFailuresBeforePublication(t *testing.T) {
	for _, tc := range []struct{ branch, want string }{
		{"main", "branchConflict"},
		{"bad..name", "invalidBranch"},
		{"topic", "gitFailed"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			f := newFixture(t)
			if tc.want == "gitFailed" {
				interceptGit(t, `if [ "$5" = worktree ] && [ "$6" = move ]; then exit 1; fi`)
			}
			failed := f.create(api.SpaceInput{Name: "Topic", Branch: tc.branch, Repos: []api.Pick{{RepositoryID: "web"}}})
			if failed.Ready || failed.Repos[0].Error != tc.want || failed.Repos[0].BaseSHA != "" {
				t.Fatalf("unexpected failure: %+v", failed)
			}
			assertNoCheckout(t, f.path("", "web"))
			assertNoCheckout(t, filepath.Join(f.workspace, ".grasp-spaces", failed.ID, "web"))
		})
	}
}

func TestFirstCheckoutPreservesLateDirectoryOccupants(t *testing.T) {
	for _, occupied := range []string{"root", "linked"} {
		t.Run(occupied, func(t *testing.T) {
			f := newFixture(t)
			in := worktree.CheckoutInput{Tree: worktree.Tree{RepoDir: "web", SpaceID: uuid.NewString(), URL: f.repositories["web"].RepoURL, Branch: "topic"}, AllowClone: true}
			taken, other := f.path("", "web"), filepath.Join(f.workspace, ".grasp-spaces", in.SpaceID, "web")
			if occupied == "linked" {
				taken, other = other, taken
			}
			t.Setenv("TAKEN", taken)
			interceptGit(t, `if [ "$5" = worktree ] && [ "$6" = move ]; then
    mkdir "$TAKEN"
    printf draft > "$TAKEN/local"
fi`)
			got, err := f.sb.PrepareWorktree(t.Context(), in)
			if err != nil || got.Error != "unsafeDirectory" || read(t, filepath.Join(taken, "local")) != "draft" {
				t.Fatalf("late directory collision: %+v %v", got, err)
			}
			assertNoCheckout(t, other)
		})
	}
}

func TestFirstCheckoutReplayKeepsPublishedWorktrees(t *testing.T) {
	f := newFixture(t)
	in := worktree.CheckoutInput{AllowClone: true, Tree: worktree.Tree{
		RepoDir: "web", SpaceID: uuid.NewString(), URL: f.repositories["web"].RepoURL, Branch: "topic",
	}}
	first, err := f.sb.PrepareWorktree(t.Context(), in)
	if err != nil || !first.Confirmed(in.Tree) {
		t.Fatalf("first checkout: %+v %v", first, err)
	}
	root := f.path("", "web")
	linked := filepath.Join(f.workspace, ".grasp-spaces", in.SpaceID, "web")
	write(t, filepath.Join(root, "price.txt"), "root edit")
	write(t, filepath.Join(linked, "price.txt"), "workspace edit")
	listing := f.git(root, "worktree", "list", "--porcelain")

	// A caller that lost the original reply can still have permission to clone.
	replay, err := f.sb.PrepareWorktree(t.Context(), in)
	if err != nil || !replay.Confirmed(in.Tree) || replay.BaseSHA != first.BaseSHA {
		t.Fatalf("lost checkout receipt: %+v %v", replay, err)
	}
	in.SpaceID = uuid.NewString()
	failed, err := f.sb.PrepareWorktree(t.Context(), in)
	if err != nil || failed.Error != "sourceChanged" {
		t.Fatalf("occupied branch and edited source: %+v %v", failed, err)
	}
	if read(t, filepath.Join(root, "price.txt")) != "root edit" || read(t, filepath.Join(linked, "price.txt")) != "workspace edit" ||
		f.git(root, "worktree", "list", "--porcelain") != listing {
		t.Fatal("replay or a later failure replaced a published checkout")
	}
}

func TestFirstCheckoutInterruptedPublication(t *testing.T) {
	for _, mode := range []string{"edited", "replaced"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t)
			in := worktree.CheckoutInput{AllowClone: true, Tree: worktree.Tree{
				RepoDir: "web", SpaceID: uuid.NewString(), URL: f.repositories["web"].RepoURL, Branch: "topic",
			}}
			root := f.path("", "web")
			target := filepath.Join(f.workspace, ".grasp-spaces", in.SpaceID, "web")
			// Inject an I/O failure after the base is visible, at the second rename.
			hook := t.TempDir()
			t.Setenv("PYTHONPATH", hook)
			t.Setenv("PUBLISHED", root)
			t.Setenv("WORKTREE", target)
			t.Setenv("WRITER", mode)
			write(t, filepath.Join(hook, "sitecustomize.py"), `import os
from pathlib import Path
rename = Path.rename
def fail(self, target):
    if str(target) == os.environ["WORKTREE"]:
        base = Path(os.environ["PUBLISHED"])
        assert (base / ".git").is_dir()
        if os.environ["WRITER"] == "replaced":
            rename(base, base.with_name("previous"))
            base.mkdir()
        (base / "draft").write_text("saved")
        raise OSError("interrupted checkout")
    return rename(self, target)
Path.rename = fail
`)
			out, err := f.sb.PrepareWorktree(t.Context(), in)
			if err != nil || out.Error != "gitFailed" {
				t.Fatalf("interrupted publication: %+v %v", out, err)
			}
			assertNoCheckout(t, target)
			if mode == "replaced" {
				if read(t, filepath.Join(root, "draft")) != "saved" {
					t.Fatal("moved a replacement directory")
				}
				return
			}
			assertNoCheckout(t, root)
			saved, err := filepath.Glob(filepath.Join(f.source(), ".grasp-checkout-*", "web", "draft"))
			if err != nil || len(saved) != 1 || read(t, saved[0]) != "saved" {
				t.Fatalf("lost concurrent edit: %v %v", saved, err)
			}
			t.Setenv("PYTHONPATH", "")
			retry, err := f.sb.PrepareWorktree(t.Context(), in)
			if err != nil || !retry.Confirmed(in.Tree) {
				t.Fatalf("retry after interrupted publication: %+v %v", retry, err)
			}
		})
	}
}
