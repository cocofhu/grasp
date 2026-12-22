package app

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api"
)

func TestRepositoryProjectionPreservesBranchChoice(t *testing.T) {
	for _, tc := range []struct{ url, dir, branch, want string }{
		{"https://example.org/a/catalog.git", "catalog", " ", ""},
		{"", "repo", " topic ", "topic"},
	} {
		p := api.Repository{RepoURL: tc.url, DefaultBranch: "release"}
		got := fromRepository(&p, tc.branch, 1)
		if got.RepoDirName != tc.dir || got.Branch != tc.want || got.Position != 1 {
			t.Errorf("projection: %+v", got)
		}
	}
}
