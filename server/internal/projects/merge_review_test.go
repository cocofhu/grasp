package projects_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/projects/api"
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
