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
	pool := Pool{ID: "west", RunnerURL: "wss://pool.test/runner", Secret: rand.Text() + rand.Text()}
	svc.cfg.Pool = pool
	ctx := t.Context()
	if _, err := svc.Create(ctx, CreateRequest{Labels: map[string]string{"grasp.gateway.id": "east"}}); err == nil {
		t.Fatal("cross-pool create")
	}
	row, err := svc.Create(ctx, CreateRequest{
		Labels: map[string]string{"grasp.gateway.id": pool.ID},
		Env:    map[string]string{link.RunnerCAEnv: "untrusted", link.RunnerKeyEnv: "supplied"}})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, row.ID)
	spec := drv.LastCreate()
	if spec.Env[link.RunnerCAEnv] != "" {
		t.Fatal("trusted a user supplied CA")
	}
	a := link.Agent{Generation: spec.Env[link.GenerationEnv], Pool: pool.ID, Instance: row.ID, Key: spec.Env[link.RunnerKeyEnv]}
	if !a.IssuedBy(pool.Secret) || spec.Env[link.GatewayEnv] != pool.RunnerURL {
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
	pool.RunnerURL = "wss://replacement.test/runner"
	if err := pool.ValidateStore(ctx, st); err != nil {
		t.Fatal("cannot recover a stopped sandbox after changing the Gateway URL", err)
	}
	cfg := svc.cfg
	cfg.Pool = pool
	svc = New(drv, st, cfg)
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
	if drv.LastCreate().Env[link.GatewayEnv] != pool.RunnerURL {
		t.Fatal("cold restore did not use the current Gateway URL")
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

const initialGateway = "wss://a.example/runner"

func TestPoolPinsEmptyInstallation(t *testing.T) {
	s, _ := sharedService(t)
	s.cfg.Pool.RunnerURL = initialGateway
	_, d := poolCluster("uid")
	s.cfg.Pool.Target = d.Target()
	s.cfg.Pool.Target.Endpoint = "https://cluster.example"
	if err := s.cfg.Pool.ValidateStore(t.Context(), s.store); err != nil {
		t.Fatal(err)
	}
	checkPoolRestarts(t, s)
}

func TestPoolRestartsWithRunningSandbox(t *testing.T) {
	s, _ := sharedService(t)
	s.cfg.Pool.RunnerURL = initialGateway
	cs := attachRecoveryCluster(t, s)
	ctx := t.Context()
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	checkPoolRestarts(t, s)

	drv := k8sdriver.NewFromClient(cs, k8sdriver.Options{Namespace: s.cfg.Pool.Target.Namespace})
	cfg := s.cfg
	cfg.Pool.Target = drv.Target()
	cfg.Pool.RunnerURL = "wss://replacement.example/runner"
	st := replicaStore(t)
	if err := cfg.Pool.ValidateStore(ctx, st); err != nil {
		t.Fatal(err)
	}
	peer := New(drv, st, cfg)
	if err := peer.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	peer.ReconcileOnStartup(ctx)
	got, err := peer.Get(sb.ID)
	if err != nil || got.Status != models.StatusRunning || mustBinding(t, got) != mustBinding(t, sb) {
		t.Fatal("restart lost the running allocation", err)
	}
}

func checkPoolRestarts(t *testing.T, s *SandboxService) {
	t.Helper()
	ctx := t.Context()
	// Compare the sealed claim, its revision and the complete recovery rows.
	snapshot := func(t *testing.T) string {
		t.Helper()
		var state string
		err := s.store.C.DB.QueryRowContext(ctx, `
			SELECT json_build_array(body, revision, (SELECT json_agg(s ORDER BY id) FROM sandboxes s))::text
			FROM gateway_state WHERE name='gateway/pool/v1'`).Scan(&state)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	before := snapshot(t)
	st := replicaStore(t)
	_, other := poolCluster("recreated")
	for _, tc := range []struct {
		name   string
		change func(*Pool)
		accept bool
	}{
		{"multiple origins", func(q *Pool) { q.RunnerURL = initialGateway + ",wss://b.example/runner" }, false},
		{"wrong path", func(q *Pool) { q.RunnerURL = "wss://a.example/other" }, false},
		{"insecure", func(q *Pool) { q.RunnerURL = "ws://localhost/runner" }, false},
		{"new port", func(q *Pool) { q.RunnerURL = "wss://a.example:8443/runner" }, true},
		{"replace", func(q *Pool) { q.RunnerURL = "wss://other.example/runner" }, true},
		{"missing URL", func(q *Pool) { q.RunnerURL = "" }, false},
		{"signing key", func(q *Pool) { q.Secret = rand.Text() + rand.Text() }, false},
		{"pool ID", func(q *Pool) { q.ID = "another" }, false},
		{"driver", func(q *Pool) { q.Target.Kind = "docker" }, false},
		{"namespace", func(q *Pool) { q.Target.Namespace = "other" }, false},
		{"namespace UID", func(q *Pool) { q.Target.NamespaceIdentity = other }, false},
		{"endpoint", func(q *Pool) { q.Target.Endpoint = "https://another.example" }, false},
		{"dialect", func(q *Pool) { q.Target.Dialect = "other" }, false},
		{"credential", func(q *Pool) { q.Target.CredentialID = "other-account" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := s.cfg.Pool
			tc.change(&q)
			if err := q.ValidateStore(ctx, st); (err == nil) != tc.accept {
				t.Errorf("ValidateStore returned %v, want accepted=%t", err, tc.accept)
			}
			if snapshot(t) != before {
				t.Error("pool verification rewrote the claim or recovery records")
			}
		})
	}
	// Prove the original configuration can still start without issuing writes.
	st.C.DB.SetMaxOpenConns(1)
	if _, err := st.C.DB.ExecContext(ctx, "SET default_transaction_read_only = on"); err != nil {
		t.Fatal(err)
	}
	if err := s.cfg.Pool.ValidateStore(ctx, st); err != nil {
		t.Fatal("initial replica no longer starts", err)
	}
}

func TestPoolChecksSavedRuntimeBinding(t *testing.T) {
	s, _, st := testService(t)
	ctx := t.Context()
	p := s.cfg.Pool
	if err := p.ValidateStore(ctx, st); err != nil {
		t.Fatal(err)
	}
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	p.RunnerURL = "wss://new.example/runner"
	if err := p.ValidateStore(ctx, st); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ key, value string }{
		{link.PoolEnv, "another"},
		{link.InstanceEnv, "another"},
		{link.RunnerKeyEnv, link.Issue(p.Secret, p.ID, "another")},
		{link.GatewayEnv, ""},
		{link.GatewayEnv, "https://a.example,http://invalid.example"},
	} {
		row, err := st.Get(ctx, sb.ID)
		if err != nil {
			t.Fatal(err)
		}
		env, err := sb.Env()
		if err != nil {
			t.Fatal(err)
		}
		env[tc.key] = tc.value
		row.SetEnv(env)
		if err := st.Save(ctx, row); err != nil {
			t.Fatal(err)
		}
		before, err := st.Get(ctx, sb.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.ValidateStore(ctx, st); err == nil {
			t.Errorf("accepted invalid saved %s", tc.key)
		}
		got, err := st.Get(ctx, sb.ID)
		if err != nil || *got != *before {
			t.Fatal("validation rewrote an invalid allocation", err)
		}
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
