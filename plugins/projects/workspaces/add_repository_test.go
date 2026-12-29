package projects_test

import (
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

func TestAddRepositoryRootOnly(t *testing.T) {
	f := newFixture(t, "web")
	initial := f.root.Spaces[0]
	path := "/projects/" + f.root.ID + "/repositories"
	input := api.AddRepositoryInput{Revision: f.root.Revision, SpaceRevision: initial.Revision, RepositoryID: "api", Branch: "wrong-ref"}
	request(t, f.router, "bob", "POST", path, input, 404, nil)
	var result api.Project
	request(t, f.router, "alice", "POST", path, input, 200, &result)
	r := result.Spaces[0]
	if len(r.Repos) != 2 || r.Repos[0].Branch != initial.Repos[0].Branch || !r.Repos[0].Ready || r.Repos[1].Ready || r.Ready {
		t.Fatal(r)
	}
	request(t, f.router, "alice", "POST", path, input, 409, nil)
	var fixed api.Space
	request(t, f.router, "alice", "POST", f.spaces()+"/"+initial.ID+"/retry", `{"repos":[{"repositoryId":"api","branch":"main"}]}`, 200, &fixed)
	if !fixed.Ready || len(fixed.Repos) != 2 {
		t.Fatal(fixed)
	}
}

func TestAddRepositoryPreservesWorkingTrees(t *testing.T) {
	f := newFixture(t, "web")
	ctx := t.Context()
	child, err := f.service.CreateSpace(ctx, "alice", f.root.ID, api.SpaceInput{Name: "other", RequestID: uuid.NewString()})
	if err != nil || !child.Ready {
		t.Fatal(child, err)
	}
	write(t, filepath.Join(f.path("", "web"), "draft"), "private")
	list, err := f.service.List(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	var rev int64
	for _, sp := range list[0].Spaces {
		if sp.ID == list[0].DefaultSpaceID {
			rev = sp.Revision
		}
	}
	p, err := f.service.AddRepository(ctx, "alice", f.root.ID, "", api.AddRepositoryInput{RepositoryID: "api", Revision: list[0].Revision, SpaceRevision: rev})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Spaces) != 2 {
		t.Fatal(p)
	}
	for _, sp := range p.Spaces {
		if !sp.Ready || sp.ID == child.ID && len(sp.Repos) != 1 || sp.ID == p.DefaultSpaceID && len(sp.Repos) != 2 {
			t.Fatal(sp)
		}
	}
	if read(t, filepath.Join(f.path("", "web"), "draft")) != "private" {
		t.Fatal("draft changed")
	}
}
