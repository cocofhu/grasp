package service

import (
	"context"
	"crypto/rand"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	k8sdriver "sandbox-gateway/internal/driver/kubernetes"
	"sandbox-gateway/internal/models"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/cocofhu/grasp/link"
)

func TestRunnerPoolLifecycle(t *testing.T) {
	svc, drv, st := testService(t)
	pool := Pool{ID: "west", Servers: "https://server.test", Secret: rand.Text() + rand.Text()}
	svc.cfg.Pool = pool
	ctx := t.Context()
	if _, err := svc.Create(ctx, CreateRequest{Labels: map[string]string{"grasp.gateway.id": "east"}}); err == nil {
		t.Fatal("cross-pool create")
	}
	row, err := svc.Create(ctx, CreateRequest{
		Labels: map[string]string{"grasp.gateway.id": pool.ID},
		Env:    map[string]string{link.RuntimeCAEnv: "untrusted", link.RuntimeKeyEnv: "supplied"}})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, row.ID)
	spec := drv.LastCreate()
	if spec.Env[link.RuntimeCAEnv] != "" {
		t.Fatal("trusted a user supplied CA")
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
	if binding(spec.Env) == saved.RuntimeBinding {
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
			row := &models.Sandbox{ID: "interrupted", Status: models.StatusCreating, Error: "old"}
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
			if tc.want == models.StatusRunning && (got.Error != "") ||
				tc.want == models.StatusError && (got.Error == "" || got.Error == "old") {
				t.Fatalf("stale recovery state: %+v", got)
			}
		})
	}
}

func TestPoolPinsEmptyInstallation(t *testing.T) {
	s, _ := sharedService(t)
	p := s.cfg.Pool
	p.Target = driver.Target{Kind: "kubernetes", Endpoint: "https://cluster.example", Namespace: "original"}
	ctx := t.Context()
	if err := p.ValidateStore(ctx, s.store); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Pool){
		func(q *Pool) { q.Secret = rand.Text() + rand.Text() },
		func(q *Pool) { q.ID = "another" },
		func(q *Pool) { q.Target.Kind = "docker" },
		func(q *Pool) { q.Target.Namespace = "other" },
		func(q *Pool) { q.Target.Endpoint = "https://another.example" },
		func(q *Pool) { q.Servers = "https://other.example" },
	} {
		q := p
		change(&q)
		if err := q.ValidateStore(ctx, s.store); err == nil {
			t.Error("conflicting replica accepted on an empty database")
		}
	}
	if err := p.ValidateStore(ctx, s.store); err != nil {
		t.Fatal("initial replica no longer starts", err)
	}
}

func TestPoolHandlesConcurrentInitialization(t *testing.T) {
	s, _, st := testService(t)
	p := s.cfg.Pool
	q := p
	q.Secret = rand.Text() + rand.Text()
	ready := make(chan struct{})
	results := make(chan error, 2)
	for _, v := range []Pool{p, q} {
		go func() { <-ready; results <- v.ValidateStore(t.Context(), st) }()
	}
	close(ready)
	if a, b := <-results, <-results; (a == nil) == (b == nil) {
		t.Fatal("expected exactly one successful pool initialization", a, b)
	}
}

func TestWrongNamespaceCannotRemoveRecord(t *testing.T) {
	s, _, st := testService(t)
	ctx := t.Context()
	cs := fake.NewSimpleClientset(&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "original", Name: "sbx-live"}})
	s.drv = k8sdriver.NewFromClient(cs, k8sdriver.Options{Namespace: "other"})
	sb := &models.Sandbox{ID: "live", Name: "sbx-live", Namespace: "original", Status: models.StatusRunning}
	if err := st.Create(ctx, sb); err != nil {
		t.Fatal(err)
	}
	if err := s.Destroy(ctx, sb.ID); err == nil {
		t.Error("reported successful deletion in wrong namespace")
	}
	got, err := st.Get(ctx, sb.ID)
	if err != nil || got.Status != models.StatusRunning || len(cs.Actions()) != 0 {
		t.Fatal("wrong namespace modified the database or contacted Kubernetes", err)
	}
	if _, err := cs.AppsV1().Deployments("original").Get(ctx, "sbx-live", metav1.GetOptions{}); err != nil {
		t.Fatal(err)
	}
	sb.Status = models.StatusDeleting
	if err := st.Save(ctx, sb); err != nil {
		t.Fatal(err)
	}
	s.ReconcileOnStartup(ctx)
	if got, err = st.Get(ctx, sb.ID); err != nil || got.Status != models.StatusDeleting {
		t.Fatal("cleanup lost original record", err)
	}
}
