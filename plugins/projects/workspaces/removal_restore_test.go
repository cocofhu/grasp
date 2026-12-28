package projects_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

func TestResumeRemovalAfterMovingArchive(t *testing.T) {
	for _, phase := range []string{"live", ".removing", ".retained"} {
		t.Run(phase, func(t *testing.T) {
			f := newFixture(t, "web")
			f.service.SetWorkspaceSessions(new(sessionRemoval))
			child := f.create(api.SpaceInput{Name: "Feature"})
			route := f.spaces() + "/" + child.ID + "/delete"
			rel := func(stage string) string {
				if stage == "live" {
					stage = ""
				}
				return filepath.Join(".grasp-spaces", stage, child.ID, "web")
			}
			original := filepath.Join(f.workspace, rel(phase))
			t.Setenv("HALT", original)
			interceptGit(t, `if [ -n "$HALT" ]; then
    if [ "$5" = worktree ] && [ "$6" = move ] && [ "$8" = "$HALT" ]; then exit 1; fi
    if [ "$PWD" = "$HALT" ] && [ "$5" = update-ref ] && [ "$6" = --no-deref ]; then exit 1; fi
fi`)
			request(t, f.router, "alice", "POST", route, "{}", 409, nil)
			t.Setenv("HALT", "")
			if phase == ".retained" {
				write(t, filepath.Join(original, "price.txt"), "late edit")
			}
			want := read(t, filepath.Join(original, "price.txt"))
			oldMeta := f.git(original, "rev-parse", "--absolute-git-dir")
			backlink := read(t, filepath.Join(oldMeta, "gitdir"))
			if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb.WorktreePreflight()); err != nil {
				t.Fatal(err)
			}
			coldRestoreProjectTo(t, f, filepath.Join(t.TempDir(), "workspace"))
			if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
				t.Fatal(err)
			}
			if phase == ".retained" {
				checkMismatchedRemoval(t, f, route, rel(phase), oldMeta)
			}
			request(t, f.router, "alice", "POST", route, "{}", 200, nil)
			saved := filepath.Join(f.workspace, rel(".retained"))
			if f.git(saved, "branch", "--show-current") != "" || read(t, filepath.Join(saved, "price.txt")) != want {
				t.Fatal("retained branch still attached or content changed")
			}
			if read(t, filepath.Join(oldMeta, "gitdir")) != backlink || f.git(original, "branch", "--show-current") != "feature" {
				t.Fatal("retry touched the original checkout")
			}
			if _, err := os.Stat(filepath.Join(f.workspace, rel("live"))); !os.IsNotExist(err) {
				t.Fatal("live workspace still present after retry")
			}
		})
	}
}

// A matching space ID alone is insufficient. Reject a different phase,
// a backlink from another archive, and a different branch before writing.
func checkMismatchedRemoval(t *testing.T, f *fixture, route, rel, originalMeta string) {
	t.Helper()
	meta := filepath.Join(f.source(), "web", ".git", "worktrees", filepath.Base(originalMeta))
	link := filepath.Join(f.workspace, rel, ".git")
	back := filepath.Join(meta, "gitdir")
	head := filepath.Join(meta, "HEAD")
	root := filepath.Clean(filepath.Join(originalMeta, "../../../../../workspace"))
	untouched := read(t, link)
	for _, tc := range []struct{ path, value string }{
		{back, filepath.Join(root, ".grasp-spaces", filepath.Base(filepath.Dir(rel)), "web", ".git")},
		{back, filepath.Join(t.TempDir(), rel, ".git")},
		{head, "ref: refs/heads/main"},
	} {
		previous := read(t, tc.path)
		value := tc.value + "\n"
		write(t, tc.path, value)
		request(t, f.router, "alice", "POST", route, "{}", 409, nil)
		if read(t, link) != untouched || read(t, tc.path) != value {
			t.Fatal("removal repaired a checkout with mismatched identity")
		}
		write(t, tc.path, previous)
	}
}

func TestCompletedRemovalSurvivesArchiveRelocation(t *testing.T) {
	f := newFixture(t, "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	child := f.create(api.SpaceInput{Name: "Feature"})
	request(t, f.router, "alice", "POST", f.spaces()+"/"+child.ID+"/delete", "{}", 200, nil)
	rel := filepath.Join(".grasp-spaces", ".retained", child.ID, "web")
	original := filepath.Join(f.workspace, rel)
	oldMeta := f.git(original, "rev-parse", "--absolute-git-dir")
	originalBack := read(t, filepath.Join(oldMeta, "gitdir"))
	coldRestoreProjectTo(t, f, filepath.Join(t.TempDir(), "workspace"))
	saved := filepath.Join(f.workspace, rel)
	link := filepath.Join(saved, ".git")
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	meta := filepath.Join(f.source(), "web", ".git", "worktrees", filepath.Base(oldMeta))
	if got := read(t, link); got != "gitdir: "+meta+"\n" || read(t, filepath.Join(meta, "gitdir")) != link+"\n" {
		t.Fatalf("retained registration outside restored root: %q", got)
	}
	if read(t, filepath.Join(oldMeta, "gitdir")) != originalBack || f.git(saved, "rev-parse", "--show-toplevel") != saved {
		t.Fatal("changed original or misdirected checkout")
	}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb.WorktreePreflight()); err != nil {
		t.Fatal(err)
	}
	f.git(saved, "ls-files", "--cached")
	f.git(filepath.Join(f.source(), "web"), "worktree", "remove", "--", saved)
}
