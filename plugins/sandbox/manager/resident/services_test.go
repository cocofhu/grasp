package resident

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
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

func TestServiceReceiptAfterReclaim(t *testing.T) {
	for _, tc := range []struct {
		name               string
		status             sandboxstate.SandboxStatus
		pending, uncertain bool
	}{
		{"removed", "", false, false},
		{"stopped", sandboxstate.SandboxStatusStopped, false, false},
		{"cleanup", sandboxstate.SandboxStatusStopped, true, true},
		{"resuming", sandboxstate.SandboxStatusResuming, false, true},
		{"unreachable", sandboxstate.SandboxStatusRunning, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := databasetest.TemporarySQLite(t)
			s := &Service{db: db}
			if tc.status != "" {
				guest := sandboxschema.Sandbox{Name: "guest", ProjectID: "app", ProjectOwner: "alice", Status: tc.status, CleanupPending: tc.pending}
				if err := db.Create(&guest).Error; err != nil {
					t.Fatal(err)
				}
			}
			for _, action := range []sandboxapi.ServiceAction{sandboxapi.ServiceSave, sandboxapi.ServiceRemove} {
				checkReceiptEdit(t, s, action, tc.uncertain)
			}
		})
	}
}

func checkReceiptEdit(t *testing.T, s *Service, action sandboxapi.ServiceAction, uncertain bool) {
	t.Helper()
	ctx := t.Context()
	store := sandboxrecords.NewServices(s.db)
	resolve := func(string, string) (string, error) { return "web", nil }
	row := sandboxrecords.ServiceRecord{Epoch: "runner", Allocation: "guest", ProjectService: sandboxapi.ProjectService{
		ID: string(action), Name: string(action), SpaceID: string(action), Directory: ".", Command: "sleep 1", RunID: "last", RunVersion: 1,
	}}
	if err := store.Save(ctx, "alice", "app", &row, false); err != nil {
		t.Fatal(err)
	}
	in := sandboxapi.ServiceInput{Action: action, Service: row.ProjectService}
	in.Service.Command = "echo changed"
	out, err := s.ProjectService(ctx, "alice", "app", in, resolve)
	if err != nil || out.Unknown != uncertain || out.Running {
		t.Fatal(out, err)
	}
	rows, err := store.List(ctx, "app")
	if err != nil {
		t.Fatal(err)
	}
	current := findService(rows, row.ID)
	switch {
	case uncertain:
		if current != row {
			t.Fatal("changed uncertain receipt", current)
		}
	case action == sandboxapi.ServiceSave:
		if current.Command != in.Service.Command || current.RunID != "" || current.RunVersion != 0 || current.Epoch != "" || current.Allocation != "" {
			t.Fatal(current)
		}
	default:
		if current.ID != "" || s.CheckServiceDependencies(ctx, "app", []string{row.SpaceID}) != nil {
			t.Fatal("workspace still blocked")
		}
	}
}

func TestRolloutServiceDefinition(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	t.Setenv("GRASP_ROLLOUT_SOURCE_TABLES", "46")
	legacy := newSandboxState(db, nil, nil, Options{}, nil)
	t.Setenv("GRASP_ROLLOUT_SOURCE_TABLES", "55")
	current := newSandboxState(db, nil, nil, Options{}, nil)
	in := sandboxapi.ServiceInput{Action: sandboxapi.ServiceSave, Service: sandboxapi.ProjectService{Directory: ".", Name: "web", Command: "node app", SpaceID: "root"}}
	resolve := func(string, string) (string, error) { return "web", nil }
	if _, err := legacy.ProjectService(t.Context(), "owner", "project", in, resolve); err == nil {
		t.Fatal("registered a dependency with legacy workspace removal")
	}
	saved, err := current.ProjectService(t.Context(), "owner", "project", in, resolve)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.CheckServiceDependencies(t.Context(), "project", []string{"root"}) == nil {
		t.Fatal("ignored an existing dependency")
	}
	in.Service, in.Action = saved.Service, sandboxapi.ServiceRemove
	if _, err := legacy.ProjectService(t.Context(), "owner", "project", in, resolve); err != nil {
		t.Fatal(err)
	}
}
