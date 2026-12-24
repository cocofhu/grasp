package projects_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

func TestBranchIdentitySurvivesSameNamedTags(t *testing.T) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	child := f.create(api.SpaceInput{Name: "Feature", Branch: "feature"})
	f.git(base, "tag", "feature")
	f.git(base, "tag", "main")
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	if review := f.review(child, "web"); review.Branch != "feature" || review.TargetBranch != "main" {
		t.Fatalf("unexpected review branches: %+v", review)
	}
	f.git(base, "tag", "next")
	if sibling := f.create(api.SpaceInput{Name: "Next", Branch: "next"}); !sibling.Ready {
		t.Fatalf("tag affected checkout: %+v", sibling)
	}
}

func TestFirstCheckoutWithStaleDefaultBranch(t *testing.T) {
	for _, ref := range []string{"main", "", "missing"} {
		t.Run("base="+ref, func(t *testing.T) {
			f := newFixture(t)
			f.repositories["web"].DefaultBranch = "old-default"
			child := f.create(api.SpaceInput{Name: "Review", Branch: "feature",
				Repos: []api.Pick{{RepositoryID: "web", BaseRef: ref}}})
			if ref == "missing" {
				if child.Ready || child.Repos[0].Error != "missingBase" {
					t.Fatalf("invalid explicit base: %+v", child)
				}
				return
			}
			if !child.Ready || child.Repos[0].BaseSHA != f.git(f.path("", "web"), "rev-parse", "origin/main") {
				t.Fatalf("checkout: %+v", child)
			}
		})
	}
}

func TestDefaultBranchAndExplicitReferences(t *testing.T) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	old := f.git(base, "rev-parse", "HEAD")
	current := f.commit("", "web", "112")
	f.git(base, "update-ref", "refs/remotes/origin/main", current)
	f.git(base, "tag", "main", old)
	empty := f.create(api.SpaceInput{Name: "Empty", Repos: []api.Pick{}})
	for _, tc := range []struct{ branch, ref, want, reason string }{
		{"rejoin", "", current, ""},
		{"ambiguous", "main", "", "ambiguousBase"},
		{"from-tag", "refs/tags/main", old, ""},
		{"from-head", "refs/heads/main", current, ""},
		{"from-origin", "origin/main", current, ""},
		{"from-short-sha", old[:9], old, ""},
	} {
		child := f.create(api.SpaceInput{Name: tc.branch, SourceSpaceID: empty.ID, Branch: tc.branch,
			Repos: []api.Pick{{RepositoryID: "web", BaseRef: tc.ref}}})
		if child.Ready != (tc.reason == "") || child.Repos[0].BaseSHA != tc.want || child.Repos[0].Error != tc.reason {
			t.Fatalf("ref %q: %+v", tc.ref, child)
		}
	}
}

func TestRetryClearedMissingBaseUsesDefaultForRejoinedRepository(t *testing.T) {
	f := newFixture(t, "web")
	empty := f.create(api.SpaceInput{Name: "Empty", Repos: []api.Pick{}})
	broken := f.create(api.SpaceInput{Name: "Restore", SourceSpaceID: empty.ID, Branch: "feature",
		Repos: []api.Pick{{RepositoryID: "web", BaseRef: "missing"}}})
	if broken.Ready || broken.Repos[0].Error != "missingBase" {
		t.Fatalf("expected missing base: %+v", broken)
	}
	var retry api.Space
	url := f.spaces() + "/" + broken.ID + "/retry"
	request(t, f.router, "alice", "POST", url, `{"repos":[{"repositoryId":"web"}]}`, 200, &retry)
	if retry.Ready || retry.Repos[0].BaseRef != "missing" {
		t.Fatalf("an omitted base changed the selection: %+v", retry)
	}
	request(t, f.router, "alice", "POST", url, `{"repos":[{"repositoryId":"web","baseRef":""}]}`, 200, &retry)
	if !retry.Ready || retry.Repos[0].BaseSHA != f.git(f.path("", "web"), "rev-parse", "HEAD") {
		t.Fatalf("base did not reset to the default branch: %+v", retry)
	}
}

func TestRetryClearsBaseAndCachedCommit(t *testing.T) {
	f := newFixture(t, "web")
	old := f.git(f.path("", "web"), "rev-parse", "HEAD")
	child := f.create(api.SpaceInput{Name: "Feature", Branch: "main", Repos: []api.Pick{{RepositoryID: "web", BaseRef: "release"}}})
	if child.Ready || child.Repos[0].BaseSHA != old || child.Repos[0].Error != "branchConflict" {
		t.Fatalf("expected a resolved base and a failed branch: %+v", child)
	}
	current := f.commit("", "web", "125")
	var ready api.Space
	request(t, f.router, "alice", "POST", f.spaces()+"/"+child.ID+"/retry",
		`{"repos":[{"repositoryId":"web","branch":"retry","baseRef":""}]}`, 200, &ready)
	if !ready.Ready || ready.Repos[0].BaseRef != "" || ready.Repos[0].BaseSHA != current {
		t.Fatalf("did not resolve the parent again: %+v", ready)
	}
}

func TestMergeOverridesNoCommitAndVerifiesHistory(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Feature", Branch: "feature"})
	source := f.commit(child.ID, "web", "125")
	target := f.path("", "web")
	write(t, filepath.Join(target, "another.txt"), "split\n")
	f.git(target, "add", "another.txt")
	f.git(target, "commit", "-m", "diverge")
	f.git(target, "config", "branch.main.mergeOptions", "--no-commit")
	review := f.review(child, "web")
	if review.Conflict || !review.Mergeable {
		t.Fatalf("clean divergence should merge: %+v", review)
	}
	out := f.merge(child, review, 200)
	if !out.Merged || out.SHA != f.git(target, "rev-parse", "HEAD") {
		t.Fatalf("not merged: %+v", out)
	}
	f.git(target, "merge-base", "--is-ancestor", source, "HEAD")
	if _, err := os.Stat(filepath.Join(target, ".git", "MERGE_HEAD")); !os.IsNotExist(err) {
		t.Fatalf("merge still open: %v", err)
	}
}
