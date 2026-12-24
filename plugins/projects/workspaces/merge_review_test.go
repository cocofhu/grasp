package projects_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

func TestMergeUpdatesPreviouslyAddedFile(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Notes"})
	source, target := f.path(child.ID, "web"), f.path("", "web")
	for _, content := range []string{"draft\n", "published\n"} {
		write(t, filepath.Join(source, "notes.txt"), content)
		f.git(source, "add", "notes.txt")
		f.git(source, "commit", "-m", "update notes")
		review := f.review(child, "web")
		if !review.Mergeable || !f.merge(child, review, 200).Merged || read(t, filepath.Join(target, "notes.txt")) != content {
			t.Fatalf("failed to publish %q: %+v", content, review)
		}
	}
}

func TestMergeRefreshesRestoredIndexWithoutStagingEdits(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Prices"})
	f.commit(child.ID, "web", "105")
	coldRestoreProject(t, f)
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	target := f.path("", "web")
	path := filepath.Join(target, "price.txt")
	review := f.review(child, "web")
	if !review.Mergeable || !f.merge(child, review, 200).Merged || read(t, path) != "105\n" {
		t.Fatal("merge after cold restore failed")
	}
	f.commit(child.ID, "web", "110")
	review = f.review(child, "web")
	t.Setenv("TARGET", target)
	interceptGit(t, `if [ "$PWD" = "$TARGET" ] && [ "$5" = update-index ] && [ "$6" = --refresh ]; then
    printf local-edit > price.txt
fi`)
	f.merge(child, review, 409)
	if read(t, path) != "local-edit" || f.git(target, "show", ":price.txt") != "105" || f.git(target, "rev-parse", "HEAD") != review.TargetSHA {
		t.Fatal("a late edit was overwritten or staged")
	}
}

func TestReviewUsesActualMergeResultForAddedPaths(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Feature"})
	target := f.path("", "web")
	addCommon := func(tree, message string) {
		t.Helper()
		write(t, filepath.Join(tree, "common.txt"), "agreed\n")
		f.git(tree, "add", "common.txt")
		f.git(tree, "commit", "-m", message)
	}
	addCommon(target, "target addition")
	addCommon(f.path(child.ID, "web"), "source addition")
	f.commit(child.ID, "web", "150")
	write(t, filepath.Join(target, "local.txt"), "local\n")
	f.git(target, "add", "local.txt")
	f.git(target, "commit", "-m", "target changes")
	before := f.git(target, "count-objects", "-v")
	review := f.review(child, "web")
	if review.Conflict || !review.Mergeable || f.git(target, "count-objects", "-v") != before {
		t.Fatalf("independent additions of identical files should merge without changing the repository during review: %+v", review)
	}
	if result := f.merge(child, review, 200); !result.Merged || read(t, filepath.Join(target, "price.txt")) != "150\n" ||
		read(t, filepath.Join(target, "common.txt")) != "agreed\n" || read(t, filepath.Join(target, "local.txt")) != "local\n" {
		t.Fatalf("merge differs from review: %+v", result)
	}
}

func TestRequiredFilterFailureLeavesTargetIntact(t *testing.T) {
	t.Run("existing filter", func(t *testing.T) { checkRequiredFilter(t, false) })
	t.Run("incoming filter", func(t *testing.T) { checkRequiredFilter(t, true) })
}

func checkRequiredFilter(t *testing.T, changeAttributes bool) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	const attributes = "z.bad filter=demo\n"
	initial := attributes
	if changeAttributes {
		initial = "# no filters\n"
	}
	write(t, filepath.Join(base, ".gitattributes"), initial)
	write(t, filepath.Join(base, "a.txt"), "old a\n")
	write(t, filepath.Join(base, "z.bad"), "old z\n")
	f.git(base, "add", "a.txt", "z.bad", ".gitattributes")
	f.git(base, "commit", "-m", "initial files")
	child := f.create(api.SpaceInput{Name: "Work"})
	local := f.path(child.ID, "web")
	write(t, filepath.Join(local, ".gitattributes"), attributes)
	write(t, filepath.Join(local, "a.txt"), "new a\n")
	write(t, filepath.Join(local, "z.bad"), "new z\n")
	f.git(local, "commit", "-am", "edit both files")
	f.git(base, "config", "filter.demo.clean", "cat")
	f.git(base, "config", "filter.demo.smudge", "false")
	f.git(base, "config", "filter.demo.required", "true")
	review := f.review(child, "web")
	if !review.Mergeable {
		t.Fatalf("review was not mergeable: %+v", review)
	}
	f.merge(child, review, 409)
	if f.git(base, "rev-parse", "HEAD") != review.TargetSHA || f.git(base, "status", "--porcelain") != "" ||
		read(t, filepath.Join(base, "a.txt")) != "old a\n" || read(t, filepath.Join(base, "z.bad")) != "old z\n" {
		t.Fatal("filter error left partial changes in target")
	}
	// A repaired filter should only run once, even when publishing the prepared files.
	t.Setenv("FILTER_MARK", filepath.Join(t.TempDir(), "smudged"))
	f.git(base, "config", "filter.demo.smudge", `test ! -e "$FILTER_MARK" && touch "$FILTER_MARK" && cat`)
	if !f.merge(child, review, 200).Merged || read(t, filepath.Join(base, "a.txt")) != "new a\n" ||
		read(t, filepath.Join(base, "z.bad")) != "new z\n" || f.git(base, "status", "--porcelain") != "" {
		t.Fatal("retry did not install the prepared files")
	}
}

func TestMergeRejectsPausedCherryPickWithCleanIndex(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Fix"})
	f.commit(child.ID, "web", "101")
	review := f.review(child, "web")
	if !review.Mergeable {
		t.Fatalf("initial review %+v", review)
	}
	target := f.path("", "web")
	before := f.git(target, "rev-parse", "HEAD")
	pick := exec.CommandContext(t.Context(), "git", "cherry-pick", "HEAD")
	pick.Dir = target
	if err := pick.Run(); err == nil {
		t.Fatal("wanted a paused empty cherry-pick")
	}
	if f.git(target, "rev-parse", "CHERRY_PICK_HEAD") != before || f.git(target, "status", "--porcelain") != "" {
		t.Fatal("expected clean, paused operation")
	}
	if current := f.review(child, "web"); current.Mergeable || !current.TargetDirty {
		t.Fatalf("paused review %+v", current)
	}
	f.merge(child, review, 409)
	if f.git(target, "rev-parse", "HEAD") != before || f.git(target, "rev-parse", "CHERRY_PICK_HEAD") != before || f.git(target, "status", "--porcelain") != "" {
		t.Fatal("merge modified the suspended operation")
	}
	f.git(target, "cherry-pick", "--abort")
	if !f.merge(child, review, 200).Merged {
		t.Fatal("merge after abort failed")
	}
}

func TestMergeRequiresCompleteTargetCheckout(t *testing.T) {
	for _, mode := range []string{"sparse", "incomplete staging"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t, "web")
			child := f.create(api.SpaceInput{Name: "Feature"})
			source, target := f.path(child.ID, "web"), f.path("", "web")
			write(t, filepath.Join(source, "price.txt"), "200\n")
			if err := os.Mkdir(filepath.Join(source, "z"), 0700); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(source, "z", "extra.txt"), "new\n")
			f.git(source, "add", "price.txt", "z/extra.txt")
			f.git(source, "commit", "-m", "update two files")
			before := f.review(child, "web")
			if !before.Mergeable || before.TargetSparse {
				t.Fatalf("unexpected full review: %+v", before)
			}
			if mode == "sparse" {
				f.git(target, "sparse-checkout", "init", "--cone")
				f.git(target, "sparse-checkout", "set", "a")
				blocked := f.review(child, "web")
				if !blocked.TargetSparse || blocked.Mergeable || blocked.Diff == "" {
					t.Fatalf("unexpected sparse review: %+v", blocked)
				}
			} else {
				interceptGit(t, `if [ "$5" = read-tree ] && [ "$7" = -u ] && [ -n "$GIT_WORK_TREE" ]; then
    "$REAL_GIT" "$@"
    rm "$GIT_WORK_TREE/z/extra.txt"
    exit 0
fi`)
			}
			// Even a review obtained before the change must not authorize publication.
			f.merge(child, before, 409)
			if f.git(target, "rev-parse", "HEAD") != before.TargetSHA || f.git(target, "status", "--short") != "" ||
				f.git(target, "show", ":price.txt") != "100" || read(t, filepath.Join(target, "price.txt")) != "100\n" {
				t.Fatal("partial checkout modified the target")
			}
			if mode == "sparse" {
				f.git(target, "sparse-checkout", "disable")
				if !f.merge(child, f.review(child, "web"), 200).Merged || read(t, filepath.Join(target, "z", "extra.txt")) != "new\n" {
					t.Fatal("full checkout did not recover")
				}
			}
		})
	}
}

func TestMergeRechecksHiddenTrackedEdits(t *testing.T) {
	for _, side := range []string{"source", "target"} {
		t.Run(side, func(t *testing.T) {
			f := newFixture(t, "web")
			child := f.create(api.SpaceInput{Name: "Prices"})
			f.commit(child.ID, "web", "150")
			repo := f.path(child.ID, "web")
			if side == "target" {
				repo = f.path("", "web")
			}
			f.git(repo, "update-index", "--skip-worktree", "price.txt")
			before := f.review(child, "web")
			if !before.Mergeable {
				t.Fatalf("unchanged tracked file blocked review: %+v", before)
			}
			index := f.git(repo, "ls-files", "-v", "--stage", "price.txt")
			draft := filepath.Join(repo, "price.txt")
			write(t, draft, "draft\n")
			review := f.review(child, "web")
			if review.Mergeable || review.Dirty != (side == "source") || review.TargetDirty != (side == "target") {
				t.Fatalf("missed local edit: %+v", review)
			}
			f.merge(child, before, 409)
			if read(t, draft) != "draft\n" || f.git(repo, "ls-files", "-v", "--stage", "price.txt") != index ||
				f.git(f.path("", "web"), "rev-parse", "HEAD") != before.TargetSHA {
				t.Fatal("blocked merge changed the draft, index, or target branch")
			}
		})
	}
}

func TestMergeRechecksVisibleEditsOnSparseSource(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Invoices"})
	source, target := f.path(child.ID, "web"), f.path("", "web")
	if err := os.Mkdir(filepath.Join(source, "other"), 0700); err != nil {
		t.Fatal(err)
	}
	omitted := filepath.Join(source, "other", "note")
	write(t, omitted, "outside sparse selection\n")
	f.git(source, "add", "other/note")
	f.commit(child.ID, "web", "150")
	f.git(source, "sparse-checkout", "init", "--cone")
	f.git(source, "sparse-checkout", "set", "assets")
	if _, err := os.Stat(omitted); !os.IsNotExist(err) {
		t.Fatalf("sparse checkout did not omit the file: %v", err)
	}
	f.git(source, "update-index", "--assume-unchanged", "price.txt")
	before := f.review(child, "web")
	if !before.Mergeable || before.Dirty || before.TargetSparse {
		t.Fatalf("clean sparse checkout blocked: %+v", before)
	}
	flags := f.git(source, "ls-files", "-v", "--stage")
	draft := filepath.Join(source, "price.txt")
	write(t, draft, "draft\n")
	if review := f.review(child, "web"); !review.Dirty || review.Mergeable {
		t.Fatalf("hidden edit missed: %+v", review)
	}
	f.merge(child, before, 409)
	if read(t, draft) != "draft\n" || f.git(source, "ls-files", "-v", "--stage") != flags ||
		f.git(target, "rev-parse", "HEAD") != before.TargetSHA {
		t.Fatal("blocked merge modified a draft, the real index or the target branch")
	}
}

func TestMergePreservesSparseSelectionAndManualDeletions(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Invoices"})
	source := f.path(child.ID, "web")
	outside := filepath.Join(source, "other", "note")
	if err := os.Mkdir(filepath.Dir(outside), 0700); err != nil {
		t.Fatal(err)
	}
	write(t, outside, "omitted\n")
	f.git(source, "add", "other/note")
	f.commit(child.ID, "web", "150")
	f.git(source, "sparse-checkout", "init", "--cone")
	f.git(source, "sparse-checkout", "set", "assets")
	before := f.review(child, "web")
	if !before.Mergeable {
		t.Fatalf("unmodified checkout should merge: %+v", before)
	}
	if err := os.MkdirAll(filepath.Dir(outside), 0700); err != nil {
		t.Fatal(err)
	}
	write(t, outside, "materialized draft\n")
	if review := f.review(child, "web"); !review.Dirty || review.Mergeable {
		t.Fatalf("materialized file outside cone ignored: %+v", review)
	}
	f.merge(child, before, 409)
	if err := os.Remove(outside); err != nil {
		t.Fatal(err)
	}
	f.git(source, "update-index", "--skip-worktree", "price.txt")
	if err := os.Remove(filepath.Join(source, "price.txt")); err != nil {
		t.Fatal(err)
	}
	if review := f.review(child, "web"); !review.Dirty || review.Mergeable {
		t.Fatalf("deletion inside sparse selection ignored: %+v", review)
	}
	f.merge(child, before, 409)
}
