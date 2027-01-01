package projects_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/membership"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
)

func TestRenameProjectKeepsWorkspacesAndCreationIdentity(t *testing.T) {
	forWorkspaceDatabases(t, func(t *testing.T, db *gorm.DB) {
		f := newProjectFixture(t, db)
		input := api.ProjectInput{Name: "Shop", RequestID: uuid.NewString(), Repos: []reporef.RepoChoice{{RepositoryID: "web"}}}
		request(t, f.router, "alice", "POST", "/projects", input, 200, &f.root)
		path := "/projects/" + f.root.ID
		dir := f.path(f.root.DefaultSpaceID, "web")
		branch := f.git(dir, "branch", "--show-current")
		want := f.root
		want.Name = strings.Repeat("🚀", 160)
		want.Revision++
		change := projectstate.RenameInput{Name: "  " + want.Name + "  ", Revision: &f.root.Revision}
		for range 2 {
			var got api.Project
			request(t, f.router, "alice", "PATCH", path, change, 200, &got)
			if !reflect.DeepEqual(got, want) || f.path(got.DefaultSpaceID, "web") != dir || f.git(dir, "branch", "--show-current") != branch {
				t.Fatalf("unexpected project after rename: %+v", got)
			}
		}
		change.Name = "Stale"
		request(t, f.router, "alice", "PATCH", path, change, 409, nil)
		var replay api.Project
		request(t, f.router, "alice", "POST", "/projects", input, 200, &replay)
		if !reflect.DeepEqual(replay, want) {
			t.Fatalf("unexpected creation replay: %+v", replay)
		}
		input.Name = want.Name
		request(t, f.router, "alice", "POST", "/projects", input, 409, nil)
	})
}

func TestRenameProjectGuards(t *testing.T) {
	f := newFixture(t)
	path := "/projects/" + f.root.ID
	for _, name := range []string{"  ", "x\ny", "x\r", "x\x00y", strings.Repeat("🚀", 161)} {
		request(t, f.router, "alice", "PATCH", path, projectstate.RenameInput{Name: name, Revision: &f.root.Revision}, 400, nil)
	}
	for _, body := range []string{"{}", "{\"name\":\"x\"}", "{\"name\":\"x\",\"revision\":-1}", "{\"name\":\"x\",\"revision\":0,\"owner\":\"bob\"}"} {
		request(t, f.router, "alice", "PATCH", path, body, 400, nil)
	}
	ctx := t.Context()
	f.service.SetMemberHooks(func(context.Context, string) error { return nil }, func(context.Context, string, string, string, string) error { return nil })
	_, err := f.service.ChangeMember(ctx, "alice", f.root.ID, "", membership.Change{Username: "bob", Role: membership.Admin, Revision: f.root.Revision})
	if err != nil {
		t.Fatal(err)
	}
	roster, err := f.service.Members(ctx, "alice", f.root.ID)
	if err != nil {
		t.Fatal(err)
	}
	change := projectstate.RenameInput{Name: "New", Revision: &roster.Revision}
	request(t, f.router, "", "PATCH", path, change, 401, nil)
	request(t, f.router, "bob", "PATCH", path, change, 404, nil)
	request(t, f.router, "alice", "PATCH", path, change, 200, nil)
	if rows, err := f.service.SharedProjects(ctx, "bob"); err != nil || len(rows) != 1 || rows[0].Name != change.Name {
		t.Fatal(rows, err)
	}
}

func TestRenameSpaceKeepsCheckoutAndCreationIdentity(t *testing.T) {
	f := newFixture(t, "web")
	input := api.SpaceInput{RequestID: uuid.NewString(), Name: "hello"}
	task := f.create(input)
	dir := f.path(task.ID, "web")
	branch := f.git(dir, "branch", "--show-current")
	path := f.spaces() + "/" + task.ID
	rename := api.RenameSpaceInput{Name: "  Investigate GitHub  ", Revision: &task.Revision}
	request(t, f.router, "", "PATCH", path, rename, 401, nil)
	request(t, f.router, "bob", "PATCH", path, rename, 404, nil)
	var got api.Space
	request(t, f.router, "alice", "PATCH", path, rename, 200, &got)
	if got.Name != "Investigate GitHub" || got.TaskID != task.TaskID || got.Revision != task.Revision+1 || got.Repos[0].Branch != task.Repos[0].Branch || f.path(task.ID, "web") != dir || f.git(dir, "branch", "--show-current") != branch {
		t.Fatalf("renamed workspace: %+v", got)
	}
	request(t, f.router, "alice", "PATCH", path, rename, 200, &got)
	rename.Name = "stale"
	request(t, f.router, "alice", "PATCH", path, rename, 409, nil)
	replay := f.create(input)
	if replay.ID != task.ID || replay.Name != got.Name || replay.Revision != task.Revision+1 {
		t.Fatalf("creation replay: %+v", replay)
	}
	copySpace := f.create(api.SpaceInput{SourceSpaceID: task.ID, Isolated: true, Name: "copy"})
	rename.Name = "Independent"
	rename.Revision = &copySpace.Revision
	request(t, f.router, "alice", "PATCH", f.spaces()+"/"+copySpace.ID, rename, 200, &got)
	if got.TaskID != task.TaskID || got.Name != rename.Name || f.create(input).Name != replay.Name {
		t.Fatal("renaming a copy changed its task")
	}
}

func TestRenameRootSpaceValidatesUnicodeAndKeepsProjectName(t *testing.T) {
	f := newFixture(t)
	row := f.root.Spaces[0]
	path := f.spaces() + "/" + row.ID
	for _, bad := range []string{"  ", "x\ny", "x\r", "x\x00y", strings.Repeat("🚀", 161)} {
		request(t, f.router, "alice", "PATCH", path, api.RenameSpaceInput{Name: bad, Revision: &row.Revision}, 400, nil)
	}
	request(t, f.router, "alice", "PATCH", path, map[string]string{"name": "missing revision"}, 400, nil)
	name := strings.Repeat("🚀", 160)
	request(t, f.router, "alice", "PATCH", path, api.RenameSpaceInput{Name: name, Revision: &row.Revision}, 200, nil)
	list, err := f.service.List(t.Context(), "alice")
	if err != nil || list[0].Spaces[0].Name != name || list[0].Name != f.root.Name {
		t.Fatalf("root rename: %+v %v", list, err)
	}
}
