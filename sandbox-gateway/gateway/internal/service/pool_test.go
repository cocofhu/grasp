package service

import (
	"context"
	"crypto/rand"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"

	"github.com/cocofhu/grasp/link"
)

func TestRunnerPoolLifecycle(t *testing.T) {
	svc, drv, st := testService(t)
	pool := Pool{ID: "west", Servers: "https://server.test", Secret: rand.Text() + rand.Text()}
	svc.cfg.Pool = pool
	ctx := t.Context()
	if _, err := svc.Create(ctx, CreateRequest{}); err == nil {
		t.Fatal("unbound create")
	}
	row, err := svc.Create(ctx, CreateRequest{
		Labels: map[string]string{"grasp.gateway.id": pool.ID},
		Env:    map[string]string{"PREVIEW_DIRECT": "1", link.RuntimeKeyEnv: "supplied"}, Ports: []int{80, 3010},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, row.ID)
	spec := drv.LastCreate()
	if !spec.Runtime || len(spec.Ports)+len(spec.InternalPorts) != 0 || spec.Env["PREVIEW_DIRECT"] != "" {
		t.Fatal("published a port")
	}
	a := link.Agent{Pool: pool.ID, Instance: row.ID, Key: spec.Env[link.RuntimeKeyEnv]}
	if !a.IssuedBy(pool.Secret) || spec.Env[link.RuntimeServersEnv] != pool.Servers {
		t.Fatal("incorrect allocation")
	}
	if err := pool.ValidateStore(ctx, st); err != nil {
		t.Fatal(err)
	}
	if err := (Pool{}).ValidateStore(ctx, st); err == nil {
		t.Fatal("mode change")
	}
	if err := svc.Stop(ctx, row.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := svc.StartPrepared(ctx, row.ID, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, row.ID)
	restored, err := svc.Get(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := SavedMetadata(restored)
	if err != nil || saved.RuntimeBinding == "" || saved.RuntimeBinding == a.Binding() {
		t.Fatal("stale identity", err)
	}
	if err := svc.Reinstall(ctx, row.ID, true); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, row.ID)
	spec, _, _ = drv.LastReinstall()
	if !spec.Runtime || binding(spec.Env) == saved.RuntimeBinding {
		t.Fatal("reinstall reused runtime credential")
	}
	svc.ReconcileOnStartup(ctx)
	if err := svc.Destroy(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
}

type recoveryDriver struct {
	driver.Driver
	state atomic.Value
}

func (d *recoveryDriver) Status(context.Context, string) (driver.Status, error) {
	return d.state.Load().(driver.Status), nil
}

func TestRunnerRecoversInterruptedCreate(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first driver.Status
		want  string
	}{
		{"running", driver.StatusRunning, models.StatusRunning},
		{"missing", driver.StatusNotFound, models.StatusError},
		{"stopped", driver.StatusStopped, models.StatusStopped},
		{"failed", driver.StatusError, models.StatusError},
		{"poll", driver.StatusPending, models.StatusRunning},
		{"status", driver.StatusPending, models.StatusRunning},
		{"timeout", driver.StatusPending, models.StatusError},
		{"superseded", driver.StatusPending, models.StatusPulling},
		{"active", driver.StatusRunning, models.StatusCreating},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, drv, st := testService(t)
			svc.cfg.Pool.ID = "west"
			ctx := t.Context()
			row := &models.Sandbox{ID: "interrupted", Status: models.StatusCreating, Error: "old", EndpointsJSON: `{"80":"old"}`}
			if tc.name == "poll" {
				row.Status = models.StatusPulling
			}
			if err := st.Create(ctx, row); err != nil {
				t.Fatal(err)
			}
			if tc.name == "timeout" {
				svc.cfg.FinalizeTimeout = 100 * time.Millisecond
			}
			provider := &recoveryDriver{Driver: drv}
			provider.state.Store(tc.first)
			restarted := New(provider, st, svc.cfg)
			if tc.name == "active" {
				attempt := restarted.beginProvisioning(row.ID)
				defer restarted.finishProvisioning(row.ID, attempt)
			}
			restarted.ReconcileOnStartup(ctx)
			switch tc.name {
			case "poll":
				provider.state.Store(driver.StatusRunning)
				waitSvcRunning(t, restarted, row.ID)
			case "timeout":
				waitSvcError(t, restarted, row.ID)
			case "status", "superseded", "active":
				if tc.name == "superseded" {
					row.Status = models.StatusPulling
					if err := st.Save(ctx, row); err != nil {
						t.Fatal(err)
					}
				}
				provider.state.Store(driver.StatusRunning)
				if _, err := restarted.Status(ctx, row.ID); err != nil {
					t.Fatal(err)
				}
			}
			got, err := restarted.Get(row.ID)
			if err != nil || got.Status != tc.want {
				t.Fatalf("wanted %s after restart: %+v, %v", tc.want, got, err)
			}
			if tc.want == models.StatusRunning && (got.Error != "" || len(got.Endpoints()) != 0) ||
				tc.want == models.StatusError && (got.Error == "" || got.Error == "old") {
				t.Fatalf("stale recovery state: %+v", got)
			}
		})
	}
}
