package service

import (
	"errors"
	"strings"
	"testing"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"
)

func TestCreateRejectsUnrecoverableLayoutBeforeAllocation(t *testing.T) {
	svc, base, _ := testService(t)
	for _, dir := range []string{"/", "///", "/a/../b", "./relative"} {
		_, err := svc.Create(t.Context(), CreateRequest{Env: map[string]string{"WORKSPACE_DIR": dir}})
		if !errors.Is(err, ErrWorkspaceDir) {
			t.Fatalf("accepted workspace %q: %v", dir, err)
		}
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
	before, err := st.Get(ctx, sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Reinstall(ctx, sb.ID, false); err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, svc, sb.ID)
	after, err := st.Get(ctx, sb.ID)
	if err != nil || after.Status != models.StatusRunning || !strings.Contains(after.Error, unavailable.Error()) {
		t.Fatalf("lost reinstall failure or original status: %v %v", after, err)
	}
	if err != nil || before.EnvJSON != after.EnvJSON || before.SpecJSON != after.SpecJSON || pendingReinstall(after) {
		t.Fatal("failed image preparation rotated the existing Runtime binding", err)
	}
	if _, preserved, called := base.LastReinstall(); !called || !preserved {
		t.Fatal("destructive reinstall reached the driver after a failed image pull")
	}
	if status, err := base.Status(ctx, sb.ID); err != nil || status != driver.StatusRunning {
		t.Fatalf("previous workload stopped: %s %v", status, err)
	}
	ticket, running, err := svc.PrepareFileStop(ctx, sb.ID)
	if err != nil || !running || ticket == "" {
		t.Fatal("original workload cannot be archived", err)
	}
	if err := svc.ConfirmFileStop(ctx, sb.ID, 1, ticket); err != nil {
		t.Fatal("original workload no longer manageable", err)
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
