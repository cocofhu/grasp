package projects_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

// Interleave an external writer at an exact Git operation, without sleeps.
func interceptGit(t *testing.T, script string) {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	t.Setenv("REAL_GIT", realGit)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nset -e\n"+script+"\nexec \"$REAL_GIT\" \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestRemovalIsolatesAndRechecksIgnoredFiles(t *testing.T) {
	f := newFixture(t, "web", "api")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	base := f.path("", "web")
	write(t, filepath.Join(base, ".worktreeinclude"), ".env\n")
	write(t, filepath.Join(base, ".env"), "original")
	child := f.create(api.SpaceInput{Name: "Both"})
	copied := f.path(child.ID, "web", ".env")
	t.Setenv("SECOND", f.path(child.ID, "api"))
	t.Setenv("COPIED", copied)
	t.Setenv("SEEN", filepath.Join(t.TempDir(), "seen"))
	interceptGit(t, `if [ "$PWD" = "$SECOND" ] && [ "$5" = status ]; then
    if [ -e "$SEEN" ]; then printf edited > "$COPIED"; else touch "$SEEN"; fi
fi`)
	route := f.spaces() + "/" + child.ID + "/delete"
	request(t, f.router, "alice", "POST", route, "{}", 409, nil)
	if read(t, copied) != "edited" || read(t, filepath.Join(base, ".env")) != "original" {
		t.Fatal("concurrent changes were not restored")
	}
	t.Setenv("SECOND", "")
	write(t, copied, "original")
	request(t, f.router, "alice", "POST", route, "{}", 200, nil)
}

func TestRemovalPreservesRecreatedPathAndResumesParkedCheckout(t *testing.T) {
	f := newFixture(t, "web", "api")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	child := f.create(api.SpaceInput{Name: "Both"})
	root := f.path(child.ID)
	original := filepath.Join(root, "web")
	staged := filepath.Join(filepath.Dir(root), ".removing", filepath.Base(root), "web")
	t.Setenv("STAGED", staged)
	t.Setenv("ORIGINAL", original)
	interceptGit(t, `if [ "$PWD" = "$STAGED" ] && [ "$5" = status ]; then
    mkdir -p "$ORIGINAL"
    printf edited > "$ORIGINAL/.env"
fi`)
	route := f.spaces() + "/" + child.ID + "/delete"
	request(t, f.router, "alice", "POST", route, "{}", 409, nil)
	if read(t, filepath.Join(original, ".env")) != "edited" || read(t, filepath.Join(staged, "price.txt")) != "100\n" {
		t.Fatal("a recreated path displaced the parked checkout")
	}
	t.Setenv("STAGED", "")
	request(t, f.router, "alice", "POST", route, "{}", 409, nil)
	if err := os.Rename(original, filepath.Join(root, "..", "saved")); err != nil {
		t.Fatal(err)
	}
	request(t, f.router, "alice", "POST", route, "{}", 200, nil)
	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatal("parked checkout still exists after retry")
	}
}

func TestRemovalRetainsWritesAfterLastCheck(t *testing.T) {
	f := newFixture(t, "web", "api")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	base := f.path("", "web")
	write(t, filepath.Join(base, ".worktreeinclude"), ".env\n")
	write(t, filepath.Join(base, ".env"), "original")
	child := f.create(api.SpaceInput{Name: "Both"})
	root := filepath.Dir(f.path(child.ID))
	web, err := os.Open(f.path(child.ID, "web"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = web.Close() }()
	t.Setenv("WRITER", fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), web.Fd()))
	t.Setenv("LAST", filepath.Join(root, ".removing", child.ID, "api"))
	interceptGit(t, `if [ "$PWD" = "$LAST" ] && [ "$5" = status ]; then printf changed > "$WRITER/.env"; fi`)
	request(t, f.router, "alice", "POST", f.spaces()+"/"+child.ID+"/delete", "{}", 200, nil)
	if read(t, filepath.Join(root, ".retained", child.ID, "web", ".env")) != "changed" || read(t, filepath.Join(base, ".env")) != "original" {
		t.Fatal("concurrent edit lost")
	}
}

func TestRemovalRetryDetachesRetainedCheckout(t *testing.T) {
	f := newFixture(t, "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	child := f.create(api.SpaceInput{Name: "Feature"})
	retained := filepath.Join(f.workspace, ".grasp-spaces", ".retained", child.ID, "web")
	t.Setenv("RETAINED", retained)
	interceptGit(t, `if [ "$PWD" = "$RETAINED" ] && [ "$5" = update-ref ] && [ "$6" = --no-deref ]; then exit 1;fi`)
	route := f.spaces() + "/" + child.ID + "/delete"
	request(t, f.router, "alice", "POST", route, "{}", 409, nil)
	t.Setenv("RETAINED", "")
	write(t, filepath.Join(retained, "price.txt"), "late edit")
	f.git(retained, "switch", "-c", "different")
	request(t, f.router, "alice", "POST", route, "{}", 409, nil)
	f.git(retained, "switch", "feature")
	request(t, f.router, "alice", "POST", route, "{}", 200, nil)
	branch := f.git(retained, "branch", "--show-current")
	if branch != "" || read(t, filepath.Join(retained, "price.txt")) != "late edit" {
		t.Errorf("delete retry returned 200 but retained worktree still holds branch %q", branch)
	}
}
