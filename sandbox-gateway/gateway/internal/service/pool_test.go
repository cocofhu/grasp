package service

import (
	"crypto/rand"
	"testing"

	"sandbox-gateway/internal/driver"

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
