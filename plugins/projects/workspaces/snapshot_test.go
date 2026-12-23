package projects_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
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
	if !b.Ready || b.TaskID != a.TaskID || b.Kind != models.WorkspaceIsolated || b.ID == a.ID || len(b.Repos) != 2 {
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
	write(t, f.path(source.ID, "notes"), "later")
	check(true)
	if read(t, filepath.Join(dest, "notes")) != "original" {
		t.Fatal("retry replaced the first snapshot")
	}
	write(t, filepath.Join(dest, "notes"), "different")
	check(false)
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
	f.git(src, "add", "-N", "intended\nfile")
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
