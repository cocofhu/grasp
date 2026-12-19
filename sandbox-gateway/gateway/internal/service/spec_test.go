package service

import (
	"encoding/json"
	"errors"
	"testing"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
)

func TestCreatePersistsResolvedWorkspace(t *testing.T) {
	for _, tc := range []struct{ name, dir, env, configured, want string }{
		{"default", "", "", "", "/root/workspace"},
		{"configured", "", "", "/configured/", "/configured"},
		{"environment", "", "/original//src/", "/configured", "/original/src"},
		{"explicit", "/explicit/", "/other", "/configured", "/explicit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, drv, st := testService(t)
			cfg := svc.cfg
			cfg.WorkspaceDir = tc.configured
			svc = New(drv, st, cfg)
			req := CreateRequest{WorkspaceDir: tc.dir}
			if tc.env != "" {
				req.Env = map[string]string{"WORKSPACE_DIR": tc.env}
			}
			sb, err := svc.Create(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, svc, sb.ID)
			actual := drv.LastCreate()
			if actual.WorkspaceDir != tc.want || tc.env != "" && actual.Env["WORKSPACE_DIR"] != tc.want {
				t.Fatalf("driver workspace = %q, env = %q", actual.WorkspaceDir, actual.Env["WORKSPACE_DIR"])
			}
			if req.Env["WORKSPACE_DIR"] != tc.env {
				t.Fatal("Create modified its input")
			}
			svc.cfg.WorkspaceDir = "/changed"
			if err := svc.Stop(t.Context(), sb.ID, 1); err != nil {
				t.Fatal(err)
			}
			row, err := svc.Get(sb.ID)
			if err != nil {
				t.Fatal(err)
			}
			if metadata, err := SavedMetadata(row); err != nil || metadata.WorkspaceDir != tc.want {
				t.Fatalf("stored workspace = %q, %v", metadata.WorkspaceDir, err)
			}
			if err := svc.StartPrepared(t.Context(), sb.ID, driver.StartOptions{}); err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, svc, sb.ID)
			if got := drv.LastCreate().WorkspaceDir; got != tc.want {
				t.Fatalf("recreated in %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInvalidSpecLeavesExistingWorkloadUntouched(t *testing.T) {
	svc, base, st := testService(t)
	svc.drv = &publishDriver{Driver: base}
	sb, err := svc.Create(t.Context(), CreateRequest{Env: map[string]string{"WORKSPACE_DIR": "/saved"}})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	original, err := svc.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	with := func(edit func(*driver.Spec)) string {
		t.Helper()
		var spec driver.Spec
		if err := json.Unmarshal([]byte(original.SpecJSON), &spec); err != nil {
			t.Fatal(err)
		}
		edit(&spec)
		data, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, tc := range []struct{ name, saved string }{
		{"malformed env", original.SpecJSON}, {"null label", original.SpecJSON},
		{"missing", ""}, {"truncated", "{"}, {"empty", "{}"}, {"null", "null"},
		{"different sandbox", with(func(s *driver.Spec) { s.ID = "another" })},
		{"different image", with(func(s *driver.Spec) { s.Image = "another" })},
		{"missing ports", with(func(s *driver.Spec) { s.Ports = nil })},
		{"different resources", with(func(s *driver.Spec) { s.Resources.MemoryMB++ })},
		{"missing workspace", with(func(s *driver.Spec) { s.WorkspaceDir = "" })},
		{"relative workspace", with(func(s *driver.Spec) { s.WorkspaceDir = "relative" })},
		{"ambiguous path", with(func(s *driver.Spec) { s.WorkspaceDir = "/a/../saved" })},
		{"conflicting workspace", with(func(s *driver.Spec) { s.WorkspaceDir = "/other" })},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := *original
			bad.SpecJSON = tc.saved
			switch tc.name {
			case "malformed env":
				bad.EnvJSON = `{"a":"value","invalid":3}`
			case "null label":
				bad.LabelsJSON = `{"owner":null}`
			}
			if err := st.Save(t.Context(), &bad); err != nil {
				t.Fatal(err)
			}
			if metadata, err := SavedMetadata(&bad); !errors.Is(err, errInvalidSpec) || metadata.WorkspaceDir != "" {
				t.Fatalf("invented workspace %q (%v)", metadata.WorkspaceDir, err)
			}
			if err := svc.Stop(t.Context(), sb.ID, 1); !errors.Is(err, errInvalidSpec) {
				t.Fatalf("stop = %v", err)
			}
			if err := svc.Reinstall(t.Context(), sb.ID, false); !errors.Is(err, errInvalidSpec) {
				t.Fatalf("reinstall = %v", err)
			}
			if _, err := svc.PublishPort(t.Context(), sb.ID, 5173); !errors.Is(err, errInvalidSpec) {
				t.Fatalf("publish = %v", err)
			}
			if err := svc.StartPrepared(t.Context(), sb.ID, driver.StartOptions{}); !errors.Is(err, errInvalidSpec) {
				t.Fatalf("retained start = %v", err)
			}
			row, err := st.Get(t.Context(), sb.ID)
			if err != nil || row.Status != original.Status || row.SpecJSON != tc.saved || row.EnvJSON != bad.EnvJSON || row.LabelsJSON != bad.LabelsJSON {
				t.Fatalf("invalid spec changed the saved state: %v", err)
			}
			if status, _ := base.Status(t.Context(), sb.ID); status != driver.StatusRunning {
				t.Fatalf("workload status = %s", status)
			}
			if _, _, called := base.LastReinstall(); called {
				t.Fatal("driver received a reinstall or port change")
			}
		})
	}
}

func TestColdStartRefusesMissingSpecBeforeRecreation(t *testing.T) {
	svc, drv, st := testService(t)
	row := &models.Sandbox{ID: "released", Image: "image", Status: models.StatusStopped, WorkloadReleased: true}
	row.SetEnv(map[string]string{"WORKSPACE_DIR": "/stale"})
	if err := st.Create(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	if err := svc.StartPrepared(t.Context(), row.ID, driver.StartOptions{}); !errors.Is(err, errInvalidSpec) {
		t.Fatalf("cold restore = %v", err)
	}
	got, err := st.Get(t.Context(), row.ID)
	if err != nil || got.Status != models.StatusStopped || !got.WorkloadReleased || got.SpecJSON != "" || drv.LastCreate() != nil {
		t.Fatalf("invalid record was replaced: %v", err)
	}
}

func TestSavedUnlimitedResourcesRespectCurrentPolicy(t *testing.T) {
	svc, drv, _ := testService(t)
	svc.cfg.Resources = config.ResourcePolicy{}
	sb, err := svc.Create(t.Context(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	for _, caps := range []config.ResourceDefaults{
		{DefaultCPUCores: 1, MaxCPUCores: 2},
		{DefaultMemoryMB: 1024, MaxMemoryMB: 2048},
		{DefaultDiskGi: 5, MaxDiskGi: 10},
	} {
		svc.cfg.Resources.Defaults = caps
		if err := svc.Reinstall(t.Context(), sb.ID, false); err == nil {
			t.Fatalf("unlimited reinstall allowed with %+v", caps)
		}
	}
	if _, _, called := drv.LastReinstall(); called {
		t.Fatal("a rejected reinstall reached the driver")
	}
	uncapped := config.ResourceDefaults{DefaultCPUCores: 1, DefaultMemoryMB: 1024, DefaultDiskGi: 5}
	svc.cfg.Resources.Defaults = uncapped
	if err := svc.Reinstall(t.Context(), sb.ID, true); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	if got, _, called := drv.LastReinstall(); !called || got.Resources != (driver.Resources{}) {
		t.Fatal("new defaults overwrote the original limits")
	}
	if err := svc.Stop(t.Context(), sb.ID, 1); err != nil {
		t.Fatal(err)
	}
	svc.cfg.Resources = testResources()
	if err := svc.StartPrepared(t.Context(), sb.ID, driver.StartOptions{}); err == nil {
		t.Fatal("unlimited cold restore allowed under current caps")
	}
	if got, err := svc.Get(sb.ID); err != nil || !got.WorkloadReleased || got.Status != models.StatusStopped {
		t.Fatalf("rejected restore changed the saved state: %v", err)
	}
}

func TestDockerDefaultLimitsSurviveColdStartAndReinstall(t *testing.T) {
	cfg, err := config.DefaultForDriver("docker")
	if err != nil {
		t.Fatal(err)
	}
	svc, drv, _ := testService(t)
	svc.cfg.Resources = cfg.ResourcePolicy()
	sb, err := svc.Create(t.Context(), CreateRequest{MemoryMB: 1024})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	want := driver.Resources{MemoryMB: 1024}
	if err := svc.Stop(t.Context(), sb.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := svc.StartPrepared(t.Context(), sb.ID, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	if got := drv.LastCreate().Resources; got != want {
		t.Fatalf("cold start changed limits from %+v to %+v", want, got)
	}
	if err := svc.Reinstall(t.Context(), sb.ID, true); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	if got, _, called := drv.LastReinstall(); !called || got.Resources != want {
		t.Fatal("reinstall changed the saved limits")
	}
}
