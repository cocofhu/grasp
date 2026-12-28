package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"sandbox-gateway/internal/driver"
)

type preparingDriver struct {
	driver.Driver
	options driver.StartOptions
	fail    bool
	started bool
}

func (d *preparingDriver) PrepareStart(_ context.Context, _ string, opts driver.StartOptions) error {
	d.options = opts
	if d.fail {
		return errors.New("repair failed")
	}
	return nil
}

func (d *preparingDriver) Start(ctx context.Context, id string) error {
	d.started = true
	return d.Driver.Start(ctx, id)
}

func TestPreparedResumeRepairsRetainedWorkloadAndPersistsFreshInputs(t *testing.T) {
	svc, drv, st := testService(t)
	poolDelivery(t, svc, "https://pool.invalid", "http://reader.invalid")
	sb, err := svc.Create(context.Background(), CreateRequest{Bootstrap: testBatch(), Env: map[string]string{"SSH_KEY": "original-key"}})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	// Simulate a retained workload observed after a provider-side pause.
	if err := drv.Stop(context.Background(), sb.ID); err != nil {
		t.Fatal(err)
	}
	prepared := &preparingDriver{Driver: drv, fail: true}
	svc.drv = prepared
	opts := driver.StartOptions{BootstrapScript: "#!/bin/bash\n", Bootstrap: testBatch()}
	opts.Bootstrap.Files = opts.Bootstrap.Files[1:]
	if err := svc.StartPrepared(context.Background(), sb.ID, opts); err == nil {
		t.Fatal("expected repair failure")
	}
	if prepared.started {
		t.Fatal("started before preparation succeeded")
	}
	if status, err := drv.Status(context.Background(), sb.ID); err != nil || status != driver.StatusStopped {
		t.Fatalf("failed repair lost resource: %s %v", status, err)
	}
	prepared.fail = false
	if err := svc.StartPrepared(context.Background(), sb.ID, opts); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	got, err := st.Get(context.Background(), sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	env, err := got.Env()
	if err != nil || got.ID != sb.ID || env["GRASP_RUNTIME_URL"] != prepared.options.RuntimeURL || env["SANDBOX_INJECT_HEADERS"] != prepared.options.RuntimeHeaders || env["SANDBOX_INJECT"] != "" || env["SSH_KEY"] != "original-key" {
		t.Fatalf("resume replaced sandbox or its grants: %+v", got)
	}
	if !strings.Contains(prepared.options.RuntimeURL, "/resume/") || prepared.options.Bootstrap != nil || prepared.options.BootstrapScript != opts.BootstrapScript || prepared.options.RuntimeHeaders == "" {
		t.Fatal("preparation inputs were dropped")
	}
}

func TestPreparedResumeRejectsNonBootstrapSandbox(t *testing.T) {
	svc, _, _ := testService(t)
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	svc.drv = &preparingDriver{Driver: svc.drv}
	if err := svc.StartPrepared(context.Background(), sb.ID, driver.StartOptions{Bootstrap: testBatch()}); err == nil {
		t.Fatal("bootstrap repair accepted for an unrelated image")
	}
}
