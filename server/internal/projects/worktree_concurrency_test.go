package projects_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/projects/api"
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
