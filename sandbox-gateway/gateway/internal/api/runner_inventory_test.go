package api

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/dbtest"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/service"

	"github.com/cocofhu/grasp/link"
)

type inventoryDriver struct {
	*fake.Driver
	beforeReturn         func(driver.Spec)
	checks, active, peak atomic.Int32
	delay                time.Duration
}

func (d *inventoryDriver) VerifyRunner(ctx context.Context, spec driver.Spec) bool {
	d.checks.Add(1)
	active := d.active.Add(1)
	defer d.active.Add(-1)
	for peak := d.peak.Load(); active > peak && !d.peak.CompareAndSwap(peak, active); peak = d.peak.Load() {
	}
	if d.delay > 0 {
		select {
		case <-time.After(d.delay):
		case <-ctx.Done():
			return false
		}
	}
	if d.beforeReturn != nil {
		d.beforeReturn(spec)
	}
	return d.Driver.VerifyRunner(ctx, spec)
}

func runnerInventory(t *testing.T, n *replica) []sandboxDTO {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/sandboxes", nil)
	req.Header.Set("Authorization", "Bearer "+testPoolKey)
	w := httptest.NewRecorder()
	n.Config.Handler.ServeHTTP(w, req)
	var result struct{ Sandboxes []sandboxDTO }
	if ctx.Err() != nil || w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatalf("inventory status %d, context %v", w.Code, ctx.Err())
	}
	return result.Sandboxes
}

func TestRunnerInventory(t *testing.T) {
	ctx := t.Context()
	pg, _ := dbtest.Postgres(t)
	roots := x509.NewCertPool()
	d := &inventoryDriver{Driver: fake.New()}
	a, b := newReplica(t, pg, roots, d), newReplica(t, pg, roots, d)
	for n, name := range map[*replica]string{a: "a", b: "b"} {
		if err := n.routes.ConfigureReplicas(name, "a="+a.URL+",b="+b.URL); err != nil {
			t.Fatal(err)
		}
	}
	const size = 12
	for range size {
		sb, err := a.svc.Create(ctx, service.CreateRequest{Env: map[string]string{"GRASP_PROJECT_RUNTIME": "1"}})
		if err != nil {
			t.Fatal(err)
		}
		waitRunning(t, a.svc, sb.ID)
	}
	d.delay = 450 * time.Millisecond
	d.checks.Store(0)
	start := time.Now()
	rows := runnerInventory(t, a)
	t.Logf("0 registered, 450ms per check: %v, checks=%d", time.Since(start), d.checks.Load())
	if len(rows) != size {
		t.Fatal("incomplete inventory", len(rows))
	}
	if got := d.checks.Load(); got != 0 {
		t.Errorf("without registrations: %d provider checks, want 0", got)
	}
	for i, row := range rows {
		if row.RunnerOnline || row.WorkspaceRevision != "" {
			t.Fatal("unregistered runner advertised")
		}
		if _, err := b.routes.Claim(ctx, "local", row.ID, row.RuntimeBinding); err != nil {
			t.Fatal(err)
		}
		if registered := i + 1; registered == 2 || registered == size {
			checkRegisteredInventory(t, a, d, rows, registered)
		}
	}
	d.delay = 0
	checkRestoreInventory(t, a, b, d, rows[0].ID)
}

func checkRegisteredInventory(t *testing.T, a *replica, d *inventoryDriver, rows []sandboxDTO, registered int) {
	t.Helper()
	d.checks.Store(0)
	d.peak.Store(0)
	start := time.Now()
	online := runnerInventory(t, a)
	t.Logf("%d registered, 450ms per check: %v, checks=%d, peak=%d", registered, time.Since(start), d.checks.Load(), d.peak.Load())
	if len(online) != len(rows) || int(d.checks.Load()) != registered || d.peak.Load() > 4 {
		t.Fatal("incomplete or unbounded verification")
	}
	for i, row := range online {
		if row.ID != rows[i].ID || row.RunnerOnline != (i < registered) || row.WorkspaceRevision != "" {
			t.Fatal("wrong order or availability", i)
		}
	}
}

func checkRestoreInventory(t *testing.T, a, b *replica, d *inventoryDriver, id string) {
	t.Helper()
	ctx := t.Context()
	row, err := a.svc.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	env, err := row.Env()
	if err != nil {
		t.Fatal(err)
	}
	p := runnerPool{b: a, agent: link.Agent{Instance: id, Pool: env[link.PoolEnv], Generation: env[link.GenerationEnv], Key: env[link.RunnerKeyEnv]}}
	p.coldStart(t)
	launch := p.agent.Binding()
	check := func(registered, private bool) {
		t.Helper()
		d.checks.Store(0)
		rows := runnerInventory(t, a)
		want := len(rows)
		if !registered {
			want--
		}
		if int(d.checks.Load()) != want {
			t.Fatalf("provider checks = %d, want %d", d.checks.Load(), want)
		}
		for _, item := range rows {
			if item.ID == id {
				if item.RuntimeBinding != launch || item.RunnerOnline || (item.WorkspaceRevision != "") != private {
					t.Fatal("incorrect restore availability")
				}
				return
			}
		}
		t.Fatal("missing recovered sandbox")
	}
	check(false, false) // Redis still points to the old launch.
	lease, err := b.routes.Claim(ctx, "local", id, launch)
	if err != nil {
		t.Fatal(err)
	}
	check(true, true)
	if err := d.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	check(true, false)
	if err := d.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	d.beforeReturn = func(spec driver.Spec) {
		if spec.ID == id {
			if removed, err := lease.Release(ctx); !removed || err != nil {
				t.Error("releasing route during verification", err)
			}
		}
	}
	check(true, false)
}
