package projects_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

func TestMergePreservesTrackedEditAfterLastStatus(t *testing.T) {
	for _, change := range []string{"update", "update and add", "delete", "conflict"} {
		t.Run(change, func(t *testing.T) {
			f := newFixture(t, "web")
			target := f.path("", "web")
			child := f.create(api.SpaceInput{Name: "Prices"})
			source := f.path(child.ID, "web")
			if change == "delete" {
				f.git(source, "rm", "price.txt")
			} else {
				write(t, filepath.Join(source, "price.txt"), "150\n")
			}
			if change == "update and add" {
				write(t, filepath.Join(source, "notes.txt"), "new")
			}
			f.git(source, "add", ".")
			f.git(source, "commit", "-m", change)
			if change == "conflict" {
				f.commit("", "web", "130")
			}
			review := f.review(child, "web")
			before := f.git(target, "show", ":price.txt")
			t.Setenv("TARGET", target)
			t.Setenv("STAGED", filepath.Join(t.TempDir(), "staged"))
			// Let Git report a clean checkout, then edit the tracked file
			// before the caller can start replacing or removing it.
			interceptGit(t, `if [ "$PWD" = "$TARGET" ]; then
    if [ "$5" = read-tree ] && [ "$7" = -u ]; then
        touch "$STAGED"
    elif [ "$5" = status ] && [ -e "$STAGED" ]; then
        "$REAL_GIT" "$@"
        printf '120\n' > price.txt
        exit 0
    fi
fi`)
			f.merge(child, review, 409)
			if read(t, filepath.Join(target, "price.txt")) != "120\n" || f.git(target, "show", ":price.txt") != before ||
				f.git(target, "rev-parse", "HEAD") != review.TargetSHA {
				t.Fatal("concurrent edit lost, staged or committed")
			}
			if _, err := os.Lstat(filepath.Join(target, "notes.txt")); !os.IsNotExist(err) {
				t.Fatal("published an addition despite a concurrent edit")
			}
		})
	}
}

func TestMergeConflictCanStillBeAborted(t *testing.T) {
	for _, style := range []string{"merge", "diff3"} {
		t.Run(style, func(t *testing.T) { checkConflictStyle(t, style) })
	}
}

func checkConflictStyle(t *testing.T, style string) {
	f := newFixture(t, "web")
	target := f.path("", "web")
	child := f.create(api.SpaceInput{Name: "Prices"})
	f.commit(child.ID, "web", "150")
	f.commit("", "web", "130")
	f.git(target, "config", "--local", "merge.conflictStyle", style)
	review := f.review(child, "web")
	if result := f.merge(child, review, 200); !result.Conflict || f.git(target, "rev-parse", "MERGE_HEAD") != review.HeadSHA {
		t.Fatal("missing conflict state")
	}
	data := read(t, filepath.Join(target, "price.txt"))
	if strings.Contains(data, "|||||||") != (style == "diff3") || f.git(target, "show", "AUTO_MERGE:price.txt") != strings.TrimSpace(data) ||
		f.git(target, "show", ":1:price.txt") != "100" || f.git(target, "show", ":2:price.txt") != "130" || f.git(target, "show", ":3:price.txt") != "150" {
		t.Fatalf("unexpected %s conflict: %s", style, data)
	}
	f.git(target, "merge", "--abort")
	if read(t, filepath.Join(target, "price.txt")) != "130\n" || f.git(target, "status", "--porcelain") != "" ||
		f.git(target, "rev-parse", "HEAD") != review.TargetSHA {
		t.Fatal("abort did not restore the reviewed target")
	}
}

func TestMergePreservesOpenTrackedWriter(t *testing.T) {
	f := newFixture(t, "web")
	target := f.path("", "web")
	child := f.create(api.SpaceInput{Name: "Prices"})
	f.commit(child.ID, "web", "150")
	review := f.review(child, "web")
	path := filepath.Join(target, "price.txt")
	fd, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fd.Close() }()
	f.merge(child, review, 409)
	if _, err := fd.WriteString("local"); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != "100\nlocal" || f.git(target, "rev-parse", "HEAD") != review.TargetSHA {
		t.Fatal("an open writer lost its file or the branch advanced")
	}
}

func TestMergePreservesRecreatedTrackedPath(t *testing.T) {
	f := newFixture(t, "web")
	target := f.path("", "web")
	child := f.create(api.SpaceInput{Name: "Prices"})
	f.commit(child.ID, "web", "150")
	review := f.review(child, "web")
	t.Setenv("TARGET", target)
	interceptGit(t, `if [ "$PWD" = "$TARGET" ] && [ "$5" = diff ] && [ "$6" = --quiet ] && [ ! -e price.txt ]; then
    printf recreated > price.txt
fi`)
	f.merge(child, review, 409)
	saved, err := filepath.Glob(filepath.Join(target, ".git", "grasp-merge-*", "price.txt"))
	if err != nil || len(saved) != 1 || read(t, saved[0]) != "100\n" || read(t, filepath.Join(target, "price.txt")) != "recreated" ||
		f.git(target, "rev-parse", "HEAD") != review.TargetSHA {
		t.Fatalf("recreated path displaced the original or the branch advanced: %v %v", saved, err)
	}
}

func TestConflictStateLockFailureLeavesCheckoutClean(t *testing.T) {
	f := newFixture(t, "web")
	target := f.path("", "web")
	child := f.create(api.SpaceInput{Name: "Prices"})
	f.commit(child.ID, "web", "150")
	f.commit("", "web", "130")
	review := f.review(child, "web")
	held := filepath.Join(target, ".git", "MERGE_HEAD.lock")
	write(t, held, "other writer")
	f.merge(child, review, 409)
	if read(t, held) != "other writer" || read(t, filepath.Join(target, "price.txt")) != "130\n" || f.git(target, "status", "--porcelain") != "" {
		t.Fatal("conflict setup changed the checkout or displaced a lock")
	}
	for _, name := range []string{"MERGE_HEAD", "index.lock", "AUTO_MERGE.lock"} {
		if _, err := os.Stat(filepath.Join(target, ".git", name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected %s: %v", name, err)
		}
	}
}
