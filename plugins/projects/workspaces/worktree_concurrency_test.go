package projects_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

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

func TestMergeRejectsSwitchDuringStatusWithoutAdvancingEitherBranch(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Update"})
	f.commit(child.ID, "web", "150")
	target := f.path("", "web")
	f.git(target, "branch", "other")
	review := f.review(child, "web")
	t.Setenv("SOURCE_TREE", f.path(child.ID, "web"))
	t.Setenv("TARGET_TREE", target)
	interceptGit(t, `if [ "$PWD" = "$SOURCE_TREE" ] && [ "$5" = status ]; then
    "$REAL_GIT" -C "$TARGET_TREE" switch -q other
fi`)
	f.merge(child, review, 409)
	if f.git(target, "branch", "--show-current") != "other" || read(t, filepath.Join(target, "price.txt")) != "100\n" {
		t.Fatal("switched checkout was overwritten")
	}
	for _, branch := range []string{"other", "main"} {
		if f.git(target, "rev-parse", branch) != review.TargetSHA {
			t.Fatalf("unexpected update to %s", branch)
		}
	}
}

func TestMergeDoesNotOverwriteIgnoredDestination(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Secrets"})
	source := f.path(child.ID, "web")
	target := f.path("", "web")
	write(t, filepath.Join(source, ".env"), "incoming")
	f.git(source, "add", "-f", ".env")
	f.git(source, "commit", "-m", "tracked in child")
	write(t, filepath.Join(target, ".env"), "local")
	review := f.review(child, "web")
	if !review.PathBlocked || review.Mergeable || review.Diff == "" {
		t.Fatalf("blocked addition misreported: %+v", review)
	}
	f.merge(child, review, 409)
	if read(t, filepath.Join(target, ".env")) != "local" || f.git(target, "rev-parse", "HEAD") != review.TargetSHA {
		t.Fatal("ignored file or target branch changed on rejection")
	}
}

func TestMergeProtectsLateIgnoredFile(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Secrets"})
	source, target := f.path(child.ID, "web"), f.path("", "web")
	write(t, filepath.Join(source, ".env"), "incoming")
	f.git(source, "add", "-f", ".env")
	f.git(source, "commit", "-m", "tracked in child")
	review := f.review(child, "web")
	t.Setenv("TARGET", target)
	interceptGit(t, `if [ "$PWD" = "$TARGET" ] && [ "$5" = read-tree ] && [ "$7" = -u ]; then
    printf local-change > .env
fi`)
	f.merge(child, review, 409)
	if read(t, filepath.Join(target, ".env")) != "local-change" || f.git(target, "rev-parse", "HEAD") != review.TargetSHA || f.review(child, "web").Mergeable {
		t.Fatal("new local file or branch lost, or review still promises a clean merge")
	}
}

func TestMergeTrackedFileDirectorySwaps(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Swap"})
	source, target := f.path(child.ID, "web"), f.path("", "web")
	path := filepath.Join(source, "price.txt")
	for _, directory := range []bool{true, false} {
		f.git(source, "rm", "-r", "price.txt")
		name := "price.txt"
		if directory {
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			name += "/new"
		}
		write(t, filepath.Join(source, name), "new content")
		f.git(source, "add", "price.txt")
		f.git(source, "commit", "-m", "swap")
		review := f.review(child, "web")
		if !review.Mergeable {
			t.Fatal("clean type change rejected")
		}
		f.merge(child, review, 200)
		if read(t, filepath.Join(target, name)) != "new content" || f.git(target, "status", "--porcelain") != "" {
			t.Fatal("invalid checkout")
		}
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

func TestMergeIndexFailurePreservesPublishedFiles(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Feature"})
	source, target := f.path(child.ID, "web"), f.path("", "web")
	write(t, filepath.Join(source, "new.txt"), "incoming")
	f.git(source, "add", "new.txt")
	f.git(source, "commit", "-m", "add file")
	review := f.review(child, "web")
	t.Setenv("TARGET", target)
	interceptGit(t, `if [ "$PWD" = "$TARGET" ] && [ "$5" = read-tree ] && [ "$6" = -i ] && [ ! -f .git/index.lock ]; then
    printf edited > new.txt
    touch .git/index.lock .git/editor-saved
    for i in $(seq 1 500); do
        if [ -e .git/opened ]; then break; fi
        sleep 0.01
    done
fi`)
	// Keep a descriptor across the failed publication and scratch cleanup.
	opened := make(chan *os.File, 1)
	path := filepath.Join(target, "new.txt")
	go func() {
		for range 500 {
			if _, err := os.Stat(filepath.Join(target, ".git/editor-saved")); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		fd, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			t.Error(err)
		}
		if err := os.WriteFile(filepath.Join(target, ".git/opened"), nil, 0600); err != nil {
			t.Error(err)
		}
		opened <- fd
	}()
	f.merge(child, review, 409)
	fd := <-opened
	if fd == nil {
		t.Fatal("editor did not open the published file")
	}
	defer func() { _ = fd.Close() }()
	if read(t, path) != "edited" || f.git(target, "rev-parse", "HEAD") != review.TargetSHA {
		t.Fatal("merge lost an in-place edit or advanced the target")
	}
	if _, err := fd.WriteString(" later"); err != nil || read(t, path) != "edited later" {
		t.Fatalf("lost a write through an open file: %v", err)
	}
}

func TestMergeRejectsUninstallableAdditionsBeforePublishing(t *testing.T) {
	for _, mode := range []string{"empty-directory", "gitlink"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t, "web")
			child := f.create(api.SpaceInput{Name: "Incoming"})
			source, target := f.path(child.ID, "web"), f.path("", "web")
			write(t, filepath.Join(source, "price.txt"), "changed")
			write(t, filepath.Join(source, "added.txt"), "new")
			if mode == "empty-directory" {
				write(t, filepath.Join(source, "vendor"), "file")
				if err := os.Mkdir(filepath.Join(target, "vendor"), 0700); err != nil {
					t.Fatal(err)
				}
			} else {
				write(t, filepath.Join(source, ".gitmodules"), "[submodule \"vendor\"]\n\tpath = vendor\n\turl = ./vendor\n")
			}
			f.git(source, "add", ".")
			if mode == "gitlink" {
				if err := os.Mkdir(filepath.Join(source, "vendor"), 0700); err != nil {
					t.Fatal(err)
				}
				f.git(source, "update-index", "--add", "--cacheinfo", "160000", f.git(source, "rev-parse", "HEAD"), "vendor")
			}
			f.git(source, "commit", "-m", "blocked addition")
			f.assertBlockedMerge(child, target)
			if mode == "empty-directory" {
				if entries, err := os.ReadDir(filepath.Join(target, "vendor")); err != nil || len(entries) != 0 {
					t.Fatalf("empty directory changed: %v %v", entries, err)
				}
			}
		})
	}
}

func (f *fixture) assertBlockedMerge(child api.Space, target string) {
	f.t.Helper()
	review := f.review(child, "web")
	if review.Mergeable || !review.PathBlocked || review.Dirty || review.TargetDirty {
		f.t.Errorf("blocked addition misreported: %+v", review)
	}
	f.merge(child, review, 409)
	if f.git(target, "rev-parse", "HEAD") != review.TargetSHA || f.git(target, "status", "--porcelain") != "" ||
		read(f.t, filepath.Join(target, "price.txt")) != "100\n" {
		f.t.Fatal("rejected merge changed target files, index or branch")
	}
}
