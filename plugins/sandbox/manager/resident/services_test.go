package resident

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

func TestServiceDefinitionAndStaleRequests(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	a, b := &Service{db: db}, &Service{db: db}
	ctx := context.Background()
	resolve := func(space, repo string) (string, error) {
		if space != "root" || repo != "web" {
			t.Fatal("wrong checkout")
		}
		return "web", nil
	}
	in := sandboxapi.ServiceInput{Action: sandboxapi.ServiceSave, Service: sandboxapi.ProjectService{Directory: "../x", Name: "preview", Command: "node app", SpaceID: "root", RepositoryID: "web"}}
	if _, err := a.ProjectService(ctx, "owner", "one", in, resolve); err == nil {
		t.Fatal("relative escape")
	}
	in.Service.Directory = "."
	first, err := a.ProjectService(ctx, "owner", "one", in, resolve)
	if err != nil {
		t.Fatal(err)
	}
	in.Service = first.Service
	in.Service.Name = "api"
	if _, err := b.ProjectService(ctx, "owner", "one", in, resolve); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ProjectService(ctx, "owner", "one", in, resolve); err == nil {
		t.Fatal("stale save")
	}
	if _, err := a.ProjectService(ctx, "owner", "two", in, resolve); err == nil {
		t.Fatal("other project")
	}
	if a.CheckServiceDependencies(ctx, "one", []string{"root"}) == nil {
		t.Fatal("service dependency")
	}
	rows, err := b.ProjectServices(ctx, "one")
	if err != nil || len(rows) != 1 || rows[0].Name != "api" {
		t.Fatal(rows, err)
	}
	in.Service = rows[0]
	in.Action = sandboxapi.ServiceRemove
	if _, err := a.ProjectService(ctx, "owner", "one", in, resolve); err != nil {
		t.Fatal(err)
	}
	if err := a.CheckServiceDependencies(ctx, "one", []string{"root"}); err != nil {
		t.Fatal(err)
	}
}
