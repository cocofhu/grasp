package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
)

// The bootstrap bearer, the pool key and the allocation credential have
// different lifetimes. Expiring a download must not prevent a reconnect.
func TestRunnerAfterBootstrapExpires(t *testing.T) {
	svc, drv, st := testService(t)
	poolDelivery(t, svc, "https://pool.invalid", "http://reader.invalid")
	svc.cfg.Pool.RootCA = "pool-ca"
	sb, err := svc.Create(t.Context(), CreateRequest{Bootstrap: testBatch()})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	spec := *drv.LastCreate()
	a := runnerIdentity(spec.Env)
	if spec.Env[link.RunnerCAEnv] != "pool-ca" || svc.RunnerOnline(t.Context(), a.Instance, a.Binding()) || !svc.currentRunner(t.Context(), sb.ID, a.Binding()) {
		t.Fatal("invalid initial launch")
	}
	row, err := st.Get(t.Context(), sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := svc.cfg.Pool.unsealBoot(spec)
	if err != nil || grant.Generation != a.Generation {
		t.Fatal("wrong launch", err)
	}
	grant.Inputs.Until = time.Now().Add(-time.Hour)
	if err = svc.cfg.Pool.sealBoot(&spec, grant); err != nil {
		t.Fatal(err)
	}
	if err = saveSpec(row, spec); err != nil {
		t.Fatal(err)
	}
	if err = st.Save(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.cfg.Pool.openBoot(spec); err == nil {
		t.Fatal("expired download authorized")
	}
	checkRegistrationScope(t, svc, a, strings.TrimPrefix(spec.Env["SANDBOX_INJECT_HEADERS"], "Authorization: Bearer "))
	if err := svc.Stop(t.Context(), sb.ID, 1); err != nil {
		t.Fatal(err)
	}
	if svc.currentRunner(t.Context(), sb.ID, a.Binding()) {
		t.Fatal("stopped Runner admitted")
	}
}

func checkRegistrationScope(t *testing.T, svc *SandboxService, a link.Agent, ticket string) {
	t.Helper()
	for _, tc := range []struct {
		path, key, generation string
		code                  int
	}{
		{"/bootstrap/", a.Key, a.Generation, 404},
		{link.RegistrationPath, ticket, a.Generation, 401},
		{link.RegistrationPath, svc.cfg.Pool.Secret, a.Generation, 401},
		{link.RegistrationPath, a.Key, "former", 401},
		// A valid launch reaches WebSocket validation even without an Upgrade.
		{link.RegistrationPath, a.Key, a.Generation, 400},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set(link.PoolHeader, a.Pool)
		req.Header.Set(link.InstanceHeader, a.Instance)
		req.Header.Set(link.GenerationHeader, tc.generation)
		req.Header.Set("Authorization", "Bearer "+tc.key)
		w := httptest.NewRecorder()
		svc.RegisterRunner(w, req)
		if w.Code != tc.code {
			t.Errorf("%s: got %d want %d", tc.path, w.Code, tc.code)
		}
	}
	for _, binding := range []string{"", "stale", a.Binding()} {
		req := httptest.NewRequest(http.MethodPost, "/stream", nil)
		req.Header.Set(link.BindingHeader, binding)
		w := httptest.NewRecorder()
		svc.ServeStream(w, req, a.Instance)
		if binding == a.Binding() && w.Code != 400 || binding != a.Binding() && w.Code != 503 {
			t.Fatal("stream validation", w.Code)
		}
	}
}

func TestRunnerRetainedGeneration(t *testing.T) {
	svc, drv, st := testService(t)
	poolDelivery(t, svc, "https://pool.invalid", "http://reader.invalid")
	sb, err := svc.Create(t.Context(), CreateRequest{Bootstrap: testBatch()})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	old := runnerIdentity(drv.LastCreate().Env)
	persistPause(t, svc, sb.ID)
	d := &preparingDriver{Driver: drv}
	svc.drv = d
	batch := testBatch()
	batch.Files = batch.Files[1:]
	if err := svc.StartPrepared(t.Context(), sb.ID, driver.StartOptions{Bootstrap: batch}); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	current := old
	current.Generation = d.options.RunnerGeneration
	if current.Generation == old.Generation || !svc.currentRunner(t.Context(), sb.ID, current.Binding()) || svc.currentRunner(t.Context(), sb.ID, old.Binding()) {
		t.Fatal("retained launch was not fenced")
	}
	peer := New(d, st, svc.cfg)
	peer.cfg.Pool.ID = "wrong"
	if peer.currentRunner(t.Context(), sb.ID, current.Binding()) {
		t.Fatal("wrong pool admitted")
	}
	if svc.currentRunner(t.Context(), "..", current.Binding()) {
		t.Fatal("invalid instance admitted")
	}
}

func TestPoolRegistrationTarget(t *testing.T) {
	ctx := t.Context()
	p := fixturePool()
	p.Target.Kind = "e2b"
	p.Target.CredentialID = "synthetic"
	standard, err := p.targetDigest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p.Target.SandboxOrigin = "https://proxy.invalid"
	proxy, err := p.targetDigest(ctx)
	if err != nil || standard == proxy {
		t.Fatal("provider change retained the same pool", err)
	}
	p.RunnerURL = "wss://pool.invalid/runner"
	if same, err := p.targetDigest(ctx); err != nil || same != proxy {
		t.Fatal("registration URL changed provider identity")
	}
	p.Target.Kind = "kubernetes"
	if _, err := p.targetDigest(ctx); err == nil {
		t.Fatal("unverified namespace")
	}
}
