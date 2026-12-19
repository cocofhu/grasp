package projects_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/projects/api"
)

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
