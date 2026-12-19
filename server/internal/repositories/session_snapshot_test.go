package repositories_test

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/repositories"
	repositoryapi "github.com/cocofhu/grasp/internal/repositories/api"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
)

func TestWorkspaceSnapshotsRejectAmbiguousRepositories(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := repositories.New(db, nil, nil)
	in := repositoryapi.Input{Name: "main", RepoURL: "https://example.org/team/main.git", DefaultBranch: "trunk"}
	first, err := svc.Create(in, "owner")
	if err != nil {
		t.Fatal(err)
	}
	in.Name = "fork"
	in.RepoURL = "https://example.org/user/main.git"
	fork, err := svc.Create(in, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Snapshot([]reporef.RepoChoice{{RepositoryID: first.ID}, {RepositoryID: fork.ID}}); repositoryErrCode(err) != apperr.RepoDirConflict {
		t.Fatalf("duplicate clone paths: %v", err)
	}
	if err = repositories.ValidateSessionRepos([]reporef.SessionRepo{{Name: "bad", Branch: "bad|branch"}}); repositoryErrCode(err) != apperr.BranchInvalidRepo {
		t.Fatalf("unsafe override: %v", err)
	}
	in.RepoDirName = "fork"
	in.Name = first.Name
	if _, err = svc.Update(fork.ID, in); repositoryErrCode(err) != apperr.NameTaken {
		t.Fatalf("duplicate rename: %v", err)
	}
	in.Name = strings.Repeat("é", 81)
	if _, err = svc.Update(fork.ID, in); repositoryErrCode(err) != apperr.NameTooLong {
		t.Fatalf("overlong name: %v", err)
	}
	if err = svc.Delete(t.Context(), fork.ID, "owner"); err == nil {
		t.Fatal("removed without a removal service")
	}
	if p, found, e := svc.Lookup(fork.ID); e != nil || !found || p.Name != fork.Name {
		t.Fatalf("rejected changes altered repository: %+v %v", p, e)
	}
	if has, e := svc.Exists("missing"); e != nil || has {
		t.Fatalf("missing repository exists: %t %v", has, e)
	}
	svc.Touch(first.ID)
	svc.Touch(fork.ID)
	list, e := svc.List()
	if e != nil || len(list) != 2 || list[0].ID != fork.ID {
		t.Fatalf("recent order: %+v %v", list, e)
	}
}

func TestSessionRepositoryDefaults(t *testing.T) {
	for _, tc := range []struct{ url, want string }{{"https://example.org/a/catalog.git", "catalog"}, {"", "repo"}} {
		p := repositoryapi.Repository{RepoURL: tc.url, DefaultBranch: "main"}
		got := repositories.FromRepository(&p, " ", 1)
		if got.RepoDirName != tc.want || got.Branch != "main" || got.Position != 1 {
			t.Errorf("projection: %+v", got)
		}
	}
}
