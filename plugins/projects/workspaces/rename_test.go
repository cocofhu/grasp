package projects_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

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
