package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"gorm.io/gorm"
)

func TestCreateRejectsUnrecoverableLayoutBeforeAllocation(t *testing.T) {
	svc, base, _ := testService(t)
	for _, dir := range []string{"/", "///", "/a/../b", "./relative"} {
		_, err := svc.Create(t.Context(), CreateRequest{Env: map[string]string{"WORKSPACE_DIR": dir}})
		if !errors.Is(err, ErrWorkspaceDir) {
			t.Fatalf("accepted workspace %q: %v", dir, err)
		}
	}
	svc.cfg.InternalPorts = svc.cfg.Ports
	if _, err := svc.Create(t.Context(), CreateRequest{}); !errors.Is(err, errInvalidSpec) {
		t.Fatalf("created sandbox without public ports: %v", err)
	}
	if rows, err := svc.List(ListFilter{}); err != nil || len(rows) != 0 || base.LastCreate() != nil {
		t.Fatalf("invalid layout left a workload or record: %v", err)
	}
}

func TestImagePullFailureDoesNotReplaceWorkloadOnReinstall(t *testing.T) {
	svc, base, st := testService(t)
	ctx := t.Context()
	unavailable := errors.New("registry unavailable")
	svc.drv = &pullGateDriver{Driver: base, pullErr: unavailable}
	sb, err := svc.Create(ctx, CreateRequest{Provider: "opencode", WorkspaceDir: "/src"})
	if err != nil {
		t.Fatal(err)
	}
	if msg := waitSvcError(t, svc, sb.ID); !strings.Contains(msg, unavailable.Error()) || base.LastCreate() != nil {
		t.Fatalf("failed initial pull reached create or lost its error: %q", msg)
	}
	restarted := New(base, st, svc.cfg)
	if err := restarted.Reinstall(ctx, sb.ID, true); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, restarted, sb.ID)
	assertProvisioningFinished(t, restarted, sb.ID)
	spec, ok := base.SpecOf(sb.ID)
	if !ok || spec.WorkspaceDir != "/src" || spec.Env["AGENT_PROVIDER"] != "opencode" {
		t.Fatal("retry lost saved workspace or provider")
	}
	if err := svc.Reinstall(ctx, sb.ID, false); err != nil {
		t.Fatal(err)
	}
	if msg := waitSvcError(t, svc, sb.ID); !strings.Contains(msg, unavailable.Error()) {
		t.Fatalf("lost reinstall failure: %q", msg)
	}
	if _, preserved, called := base.LastReinstall(); !called || !preserved {
		t.Fatal("destructive reinstall reached the driver after a failed image pull")
	}
	if status, err := base.Status(ctx, sb.ID); err != nil || status != driver.StatusRunning {
		t.Fatalf("previous workload stopped: %s %v", status, err)
	}
}

type restartProbe struct {
	driver.Driver
	status   driver.Status
	probeErr error
}

func (p restartProbe) Status(context.Context, string) (driver.Status, error) {
	return p.status, p.probeErr
}

func TestRestartNeverRoutesToStaleEndpointAfterProviderFailure(t *testing.T) {
	svc, base, st := testService(t)
	ctx := t.Context()
	sb, err := svc.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	assertProvisioningFinished(t, svc, sb.ID)
	before, err := svc.Get(sb.ID)
	if err != nil || before.Endpoints()[8765] == "" {
		t.Fatal("missing initial address")
	}
	unavailable := errors.New("provider unavailable")
	for _, tc := range []struct {
		name string
		drv  driver.Driver
		port int
		want error
	}{
		{"status", restartProbe{Driver: base, probeErr: unavailable}, 8765, unavailable},
		{"pending", restartProbe{Driver: base, status: driver.StatusPending}, 8765, nil},
		{"endpoint", &failOpsDriver{Driver: base, endpoints: unavailable}, 8765, unavailable},
		{"missing port", base, 5199, ErrEndpointNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restarted := New(tc.drv, st, svc.cfg)
			restarted.ReconcileOnStartup(ctx)
			addr, err := restarted.ConnectionTarget(ctx, sb.ID, tc.port)
			if addr != "" || err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("routed to %q with error %v", addr, err)
			}
			after, err := restarted.Get(sb.ID)
			if err != nil || after.Status != before.Status || after.SpecJSON != before.SpecJSON || after.Endpoints()[8765] != before.Endpoints()[8765] {
				t.Fatalf("probe failure damaged the recovery record: %v", err)
			}
		})
	}
	if _, err := svc.ConnectionTarget(ctx, "absent", 8765); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown sandbox: %v", err)
	}
}

func TestSnapshotPausePreservesProviderExitDiagnostics(t *testing.T) {
	svc, base, st := testService(t)
	ctx := t.Context()
	sb, err := svc.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	assertProvisioningFinished(t, svc, sb.ID)
	base.SetExit(sb.ID, &driver.ExitInfo{Reason: "OOMKilled", OOMKilled: true, ExitCode: 137})
	snapshot := New(&snapshotServiceDriver{Driver: base}, st, svc.cfg)
	if err := snapshot.Stop(ctx, sb.ID, 2); err != nil {
		t.Fatal(err)
	}
	row, err := snapshot.Get(sb.ID)
	if err != nil || row.Status != models.StatusStopped || row.WorkloadReleased {
		t.Fatal("snapshot did not retain the workload")
	}
	exit, err := snapshot.LastExit(ctx, row.Name)
	if err != nil || exit == nil || !exit.OOMKilled || exit.ExitCode != 137 {
		t.Fatalf("lost exit details: %+v %v", exit, err)
	}
	if _, err := snapshot.LastExit(ctx, "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown sandbox: %v", err)
	}
	withoutReporter := New(struct{ driver.Driver }{base}, st, svc.cfg)
	if exit, err := withoutReporter.LastExit(ctx, sb.ID); err != nil || exit != nil {
		t.Fatalf("driver without exit reporting returned %+v %v", exit, err)
	}
}

func TestPublishPortWriteFailureKeepsRecoveryInputsAtomic(t *testing.T) {
	svc, base, db := provisioningService(t)
	ctx := t.Context()
	sb, err := svc.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	assertProvisioningFinished(t, svc, sb.ID)
	before, err := svc.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("port write unavailable")
	if err := db.Callback().Update().Before("gorm:update").Register("test:fail-port-write", func(tx *gorm.DB) {
		if row, ok := tx.Statement.Dest.(*models.Sandbox); ok && row.Endpoints()[5173] != "" {
			tx.AddError(failure)
		}
	}); err != nil {
		t.Fatal(err)
	}
	pub := &publishDriver{Driver: base}
	svc.drv = pub
	if addr, err := svc.PublishPort(ctx, sb.ID, 5173); addr != "" || !errors.Is(err, failure) {
		t.Fatalf("uncommitted port reported as published: %q %v", addr, err)
	}
	after, err := svc.Get(sb.ID)
	if err != nil || after.EndpointsJSON != before.EndpointsJSON || after.SpecJSON != before.SpecJSON {
		t.Fatalf("port state partially saved: %v", err)
	}
	if _, err := svc.PublishPort(ctx, "missing", 5173); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown sandbox: %v", err)
	}

	if err := db.Callback().Update().Remove("test:fail-port-write"); err != nil {
		t.Fatal(err)
	}
	pub.publishErr = errors.New("port already published")
	addr, err := svc.PublishPort(ctx, sb.ID, 5173)
	if err != nil || addr == "" {
		t.Fatalf("retry should commit the live address without publishing twice: %q %v", addr, err)
	}
	restarted := New(pub, svc.store, svc.cfg)
	if err := restarted.Stop(ctx, sb.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := restarted.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, restarted, sb.ID)
	if _, err := restarted.ConnectionTarget(ctx, sb.ID, 5173); err != nil {
		t.Fatalf("retry lost the published port on cold restore: %v", err)
	}
}

func TestPublishPortRequiresLivePublicMapping(t *testing.T) {
	svc, base, st := testService(t)
	ctx := t.Context()
	svc.cfg.InternalPorts = []int{9222}
	sb, err := svc.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	assertProvisioningFinished(t, svc, sb.ID)
	row, err := svc.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	eps := row.Endpoints()
	eps[5173] = "expired:5173"
	row.SetEndpoints(eps)
	if err := st.Save(ctx, row); err != nil {
		t.Fatal(err)
	}
	pub := &publishDriver{Driver: base, publishErr: errors.New("private port reached publisher")}
	cfg := svc.cfg
	cfg.InternalPorts = []int{6080}
	restarted := New(pub, st, cfg)
	for _, port := range []int{9222, 6080} {
		if addr, err := restarted.PublishPort(ctx, sb.ID, port); addr != "" || !errors.Is(err, ErrEndpointNotFound) {
			t.Fatalf("accepted private mapping %d: %q %v", port, addr, err)
		}
	}
	pub.publishErr = nil
	pub.skipRegister = true
	if addr, err := restarted.PublishPort(ctx, sb.ID, 5173); addr != "" || !errors.Is(err, ErrEndpointNotFound) {
		t.Fatalf("accepted a stale mapping: %q %v", addr, err)
	}
	pub.skipRegister = false
	if _, err := restarted.PublishPort(ctx, sb.ID, 8080); err != nil {
		t.Fatal(err)
	}
	got, err := restarted.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := loadSpec(got)
	if err != nil || !slices.Equal(spec.Ports, []int{8765, 22, 8080}) || got.Endpoints()[8080] == "" {
		t.Fatalf("unexpected published ports %v: %v", spec.Ports, err)
	}
}
