package projects_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

func TestIsolatedSnapshot(t *testing.T) {
	f := newFixture(t, "web", "api")
	a := f.create(api.SpaceInput{Name: "Task"})
	for _, r := range a.Repos {
		dir := f.path(a.ID, r.RepoDirName)
		write(t, filepath.Join(dir, "price.txt"), "staged")
		write(t, filepath.Join(dir, "remove.txt"), "before")
		f.git(dir, "add", "price.txt", "remove.txt")
		write(t, filepath.Join(dir, "price.txt"), "working")
		if err := os.Remove(filepath.Join(dir, "remove.txt")); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, ".gitignore"), "omitted\n")
		write(t, filepath.Join(dir, "omitted"), "private")
		write(t, filepath.Join(dir, "new file"), "untracked")
	}
	b := f.create(api.SpaceInput{Name: "Review", SourceSpaceID: a.ID, Isolated: true})
	if !b.Ready || b.TaskID != a.TaskID || b.Kind != workspaceapi.WorkspaceIsolated || b.ID == a.ID || len(b.Repos) != 2 {
		t.Fatalf("copy failed %+v", b)
	}
	for _, r := range b.Repos {
		for _, id := range []string{a.ID, b.ID} {
			dir := f.path(id, r.RepoDirName)
			if f.git(dir, "show", ":price.txt") != "staged" || read(t, filepath.Join(dir, "price.txt")) != "working" || read(t, filepath.Join(dir, "new file")) != "untracked" {
				t.Fatal("bad snapshot")
			}
			if _, err := os.Stat(filepath.Join(dir, "remove.txt")); !os.IsNotExist(err) {
				t.Fatal("restored deleted file")
			}
		}
		if _, err := os.Stat(f.path(b.ID, r.RepoDirName, "omitted")); !os.IsNotExist(err) {
			t.Fatal("ignored file copied")
		}
		write(t, f.path(b.ID, r.RepoDirName, "price.txt"), "review")
		write(t, f.path(a.ID, r.RepoDirName, "new file"), "source edit")
		if read(t, f.path(a.ID, r.RepoDirName, "price.txt")) != "working" || read(t, f.path(b.ID, r.RepoDirName, "new file")) != "untracked" {
			t.Fatal("shared files")
		}
	}
	c := f.create(api.SpaceInput{Name: "QA", SourceSpaceID: b.ID, Isolated: true})
	if !c.Ready || c.TaskID != a.TaskID || read(t, f.path(c.ID, c.Repos[0].RepoDirName, "price.txt")) != "review" {
		t.Fatal("wrong origin", c)
	}
}

func TestIsolatedPlainDirectory(t *testing.T) {
	f := newFixture(t)
	a := f.create(api.SpaceInput{Name: "Planning"})
	if err := os.MkdirAll(f.path(a.ID, "docs"), 0755); err != nil {
		t.Fatal(err)
	}
	write(t, f.path(a.ID, "docs", "notes"), "draft")
	b := f.create(api.SpaceInput{Name: "Proof", SourceSpaceID: a.ID, Isolated: true})
	if !b.Ready || b.TaskID != a.TaskID || read(t, f.path(b.ID, "docs", "notes")) != "draft" {
		t.Fatal("missing copied document", b)
	}
	write(t, f.path(b.ID, "docs", "notes"), "edited")
	if read(t, f.path(a.ID, "docs", "notes")) != "draft" {
		t.Fatal("modified original")
	}
	f.service.SetWorkspaceSessions(&sessionRemoval{})
	if _, err := f.service.DeleteSpace(t.Context(), "alice", f.root.ID, b.ID, api.DeleteInput{}); err == nil {
		t.Fatal("deleted working files")
	}
}

func TestSnapshotReceiptRequiresPublishedCopy(t *testing.T) {
	f := newFixture(t)
	source := f.create(api.SpaceInput{Name: "Draft"})
	write(t, f.path(source.ID, "notes"), "original")
	in := worktree.CheckoutInput{
		Tree:     worktree.Tree{SpaceID: uuid.NewString()},
		Snapshot: &worktree.SnapshotInput{Source: source.ID, Members: []worktree.CheckoutInput{}},
	}
	check := func(ready bool) {
		t.Helper()
		result, err := f.sb.PrepareWorktree(t.Context(), in)
		if err != nil || (result.Error == "") != ready {
			t.Fatalf("ready=%v got %+v, %v", ready, result, err)
		}
	}
	dest := filepath.Join(filepath.Dir(f.path(source.ID)), in.SpaceID)
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := os.Remove(dest); err != nil {
		t.Fatal(err)
	}
	check(true)
	// With no repositories the original receipt hashed the same inputs.
	// It must still recognize its published copy, and reject later edits.
	stamp := filepath.Join(filepath.Dir(dest), ".snapshots", in.SpaceID)
	write(t, stamp, strings.TrimPrefix(read(t, stamp), "v2:"))
	write(t, f.path(source.ID, "notes"), "later")
	check(true)
	if read(t, filepath.Join(dest, "notes")) != "original" {
		t.Fatal("retry replaced the first snapshot")
	}
	write(t, filepath.Join(dest, "notes"), "different")
	check(false)
}

func TestSnapshotIndexFlags(t *testing.T) {
	f := newFixture(t, "web")
	a := f.create(api.SpaceInput{Name: "Task"})
	src := f.path(a.ID, "web")
	f.git(src, "update-index", "--skip-worktree", "price.txt")
	if err := os.Remove(filepath.Join(src, "price.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(src, "local\nfile"), "index")
	f.git(src, "add", "local\nfile")
	f.git(src, "update-index", "--assume-unchanged", "local\nfile")
	write(t, filepath.Join(src, "local\nfile"), "disk")
	b := f.create(api.SpaceInput{Name: "Review", SourceSpaceID: a.ID, Isolated: true})
	if !b.Ready {
		t.Fatal(b)
	}
	for _, args := range [][]string{{"ls-files", "-v", "-z"}, {"status", "--porcelain", "-z"}} {
		want, got := f.git(src, args...), f.git(f.path(b.ID, "web"), args...)
		if want != got {
			t.Fatalf("%v source %q, target %q", args, want, got)
		}
	}
}

func TestSnapshotIntentToAdd(t *testing.T) {
	f := newFixture(t, "web")
	a := f.create(api.SpaceInput{Name: "Task"})
	src := f.path(a.ID, "web")
	write(t, filepath.Join(src, "staged.txt"), "staged")
	write(t, filepath.Join(src, "empty"), "")
	f.git(src, "add", "staged.txt", "empty")
	write(t, filepath.Join(src, "staged.txt"), "edited")
	write(t, filepath.Join(src, "intended\nfile"), "intent")
	f.git(src, "rm", "--cached", "price.txt")
	write(t, filepath.Join(src, "price.txt"), "replacement\n")
	f.git(src, "add", "-N", "intended\nfile", "price.txt")
	b := f.create(api.SpaceInput{Name: "Review", SourceSpaceID: a.ID, Isolated: true})
	if !b.Ready {
		t.Fatalf("snapshot %+v", b)
	}
	for _, args := range [][]string{{"diff", "--cached", "--name-status", "-z"}, {"diff", "--name-status", "-z"}} {
		want, got := f.git(src, args...), f.git(f.path(b.ID, "web"), args...)
		if want != got {
			t.Fatalf("%v source %q, target %q", args, want, got)
		}
	}
}

func TestRootSnapshotExcludesOnlyManagedBases(t *testing.T) {
	f := newFixture(t, "web")
	root := f.root.Spaces[0]
	write(t, f.path("", "notes"), "draft")
	other := f.create(api.SpaceInput{Name: "other", Repos: []api.Pick{{RepositoryID: "api"}}})
	if !other.Ready {
		t.Fatal(other)
	}
	in := api.SpaceInput{Name: "review", SourceSpaceID: root.ID, Isolated: true}
	copy := f.create(in)
	if !copy.Ready || len(copy.Repos) != 1 || copy.Repos[0].RepoDirName != "web" {
		t.Fatalf("root snapshot: %+v", copy)
	}
	if _, err := os.Lstat(f.path(copy.ID, "api")); !os.IsNotExist(err) || read(t, f.path(copy.ID, "notes")) != "draft" {
		t.Fatal("root files or managed repositories copied incorrectly")
	}
	f.git(f.path("", "api"), "remote", "set-url", "origin", "other")
	if sp := f.create(in); sp.Ready {
		t.Fatal("unverified checkout was silently omitted")
	}
}

func TestRootSnapshotAfterLastTaskUsingCloneRemoved(t *testing.T) {
	f := newFixture(t, "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	task := f.create(api.SpaceInput{Name: "service", Repos: []api.Pick{{RepositoryID: "api"}}})
	if !task.Ready {
		t.Fatal(task)
	}
	if _, err := f.service.DeleteSpace(t.Context(), "alice", f.root.ID, task.ID, api.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	// The released repository can also be deleted from the catalog.
	delete(f.repositories, "api")
	coldRestoreProjectTo(t, f, filepath.Join(t.TempDir(), "workspace"))
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	base := f.path("", "api")
	write(t, f.path("", "notes"), "draft")
	in := api.SpaceInput{Name: "review", SourceSpaceID: f.root.DefaultSpaceID, Isolated: true}
	check := func() {
		t.Helper()
		copy := f.create(in)
		if !copy.Ready || len(copy.Repos) != 1 || copy.Repos[0].RepoDirName != "web" {
			t.Fatalf("root snapshot: %+v", copy)
		}
		if _, err := os.Lstat(f.path(copy.ID, "api")); !os.IsNotExist(err) || read(t, f.path(copy.ID, "notes")) != "draft" {
			t.Fatal("root files or retired repository copied incorrectly")
		}
	}
	check()
	// Reclaiming a detached worktree leaves the base clone in place.
	f.git(base, "worktree", "remove", "--", filepath.Join(f.workspace, ".grasp-spaces", ".retained", task.ID, "api"))
	check()
	f.git(base, "remote", "set-url", "origin", "other")
	if sp := f.create(in); sp.Ready {
		t.Fatal("silently excluded a different repository at the retired path")
	}
}

func TestRootSnapshotRequiresVerifiedLegacyReceipt(t *testing.T) {
	f := newFixture(t)
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	task := f.create(api.SpaceInput{Name: "legacy", Repos: []api.Pick{{RepositoryID: "api"}}})
	if !task.Ready {
		t.Fatal(task)
	}
	if _, err := f.service.DeleteSpace(t.Context(), "alice", f.root.ID, task.ID, api.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	// Reproduce the previous removal format, which only stored public members.
	if err := f.db.Unscoped().Model(&store.TaskSpace{}).Where("id = ?", task.ID).
		Select("Repos").Updates(&store.TaskSpace{Repos: task.Repos}).Error; err != nil {
		t.Fatal(err)
	}
	delete(f.repositories, "api")
	in := api.SpaceInput{Name: "review", SourceSpaceID: f.root.DefaultSpaceID, Isolated: true}
	if sp := f.create(in); !sp.Ready {
		t.Fatalf("detached receipt was ignored: %+v", sp)
	}
	saved := filepath.Join(f.workspace, ".grasp-spaces", ".retained", task.ID, "api")
	meta := f.git(saved, "rev-parse", "--absolute-git-dir")
	write(t, filepath.Join(meta, "grasp.json"), "null")
	if sp := f.create(in); sp.Ready {
		t.Fatal("silently excluded a directory with an invalid receipt")
	}
}

func TestSnapshotRejectsNestedGitRepository(t *testing.T) {
	f := newFixture(t, "web", "api")
	task := f.create(api.SpaceInput{Name: "task"})
	src := f.path(task.ID, "web")
	f.git(src, "init", "-b", "main", "sample")
	write(t, filepath.Join(src, "sample", "local.txt"), "draft")
	input := api.SpaceInput{Name: "copy", SourceSpaceID: task.ID, Isolated: true, RequestID: uuid.NewString()}
	sp := f.create(input)
	if sp.Ready || sp.NestedRepositoryPath() != "web/sample" {
		t.Fatalf("accepted incomplete snapshot: %+v", sp)
	}
	for _, repo := range sp.Repos {
		if repo.Ready || (repo.Error == api.NestedRepository) != (repo.RepoDirName == "web") {
			t.Fatalf("incorrect failure attribution: %+v", repo)
		}
	}
	if _, err := os.Lstat(f.path(sp.ID)); !os.IsNotExist(err) {
		t.Fatal("partially published a rejected workspace")
	}
	if err := os.RemoveAll(filepath.Join(src, "sample", ".git")); err != nil {
		t.Fatal(err)
	}
	retried := f.create(input)
	if !retried.Ready || retried.ID != sp.ID || retried.NestedRepositoryPath() != "" || read(t, f.path(retried.ID, "web", "sample", "local.txt")) != "draft" {
		t.Fatalf("retry failed: %+v", retried)
	}
}

func TestSnapshotDeletedIntent(t *testing.T) {
	f := newFixture(t, "web")
	task := f.create(api.SpaceInput{Name: "task"})
	src := f.path(task.ID, "web")
	path := filepath.Join(src, "gone")
	write(t, path, "draft")
	if err := os.Chmod(path, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(src, "gone-link")
	if err := os.Symlink("gone", link); err != nil {
		t.Fatal(err)
	}
	f.git(src, "add", "-N", "gone", "gone-link")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	sp := f.create(api.SpaceInput{Name: "copy", SourceSpaceID: task.ID, Isolated: true})
	if !sp.Ready {
		t.Fatalf("deleted intent snapshot: %+v", sp)
	}
	dest := f.path(sp.ID, "web")
	if _, err := os.Lstat(filepath.Join(dest, "gone")); !os.IsNotExist(err) {
		t.Fatal("restored deleted file")
	}
	for _, args := range [][]string{{"ls-files", "--stage", "-z"}, {"diff", "--cached", "--name-status", "-z"}, {"diff", "--name-status", "-z"}} {
		if want, got := f.git(src, args...), f.git(dest, args...); want != got {
			t.Fatalf("%v source %q target %q", args, want, got)
		}
	}
}
