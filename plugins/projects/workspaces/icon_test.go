package projects_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

func TestProjectIconPersistence(t *testing.T) {
	f := newFixture(t)
	if err := filestore.Attach(f.db, databasetest.Bucket(t.TempDir())); err != nil {
		t.Fatal(err)
	}
	icon := api.ProjectIcon{Type: api.IconPreset, Name: "leaf", Color: 4}
	in := api.ProjectInput{RequestID: uuid.NewString(), Name: "Docs", Icon: &icon}
	var p api.Project
	request(t, f.router, "alice", "POST", "/projects", in, 200, &p)
	if p.Icon == nil || *p.Icon != icon {
		t.Fatal("missing preset", p)
	}
	route := "/projects/" + p.ID + "/icon"
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 20, 20))); err != nil {
		t.Fatal(err)
	}
	for _, mark := range []api.ProjectIcon{{Type: api.IconGlyph, Name: "task", Color: 7}, {Type: api.IconImage, Name: "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())}} {
		var next api.Project
		request(t, f.router, "bob", "PATCH", route, mark, 404, nil)
		request(t, f.router, "alice", "PATCH", route, mark, 200, &next)
		projects, err := f.service.List(t.Context(), "alice")
		if err != nil || len(projects) != 2 || next.Revision <= p.Revision {
			t.Fatal(projects, err)
		}
		for _, row := range projects {
			if row.ID == p.ID && (row.Icon == nil || *row.Icon != mark || row.DefaultSpaceID != p.DefaultSpaceID) {
				t.Fatal("icon not persisted", row)
			}
		}
		p = next
	}
	for _, bad := range []api.ProjectIcon{
		{Type: api.IconPreset, Name: "other"}, {Type: api.IconGlyph, Name: "task", Color: 8},
		{Type: api.IconImage, Name: "data:image/png;base64,YWJj"}, {Type: api.IconImage, Name: "https://example.test/a.png"},
	} {
		request(t, f.router, "alice", "PATCH", route, bad, 400, nil)
		in.Icon = &bad
		request(t, f.router, "alice", "POST", "/projects", in, 400, nil)
	}
}
