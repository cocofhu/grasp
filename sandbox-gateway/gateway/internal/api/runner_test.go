package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/service"

	"github.com/cocofhu/grasp/link"
)

const testPoolKey = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func runnerAllocation(t *testing.T) (http.Handler, *service.SandboxService, link.Agent) {
	t.Helper()
	router, drv, svc, st := testRouterWithStore(t, []string{testPoolKey})
	routes, err := cluster.OpenRoutes(t.Context(), rand.Text(), os.Getenv("TEST_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(routes.Close)
	st.Routes = routes
	sb, err := svc.Create(t.Context(), service.CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, svc, sb.ID)
	env := drv.LastCreate().Env
	a := link.Agent{Pool: env[link.PoolEnv], Instance: env[link.InstanceEnv], Key: env[link.RunnerKeyEnv], Generation: env[link.GenerationEnv]}
	if !a.IssuedBy(testPoolKey) {
		t.Fatal("invalid launch")
	}
	return router, svc, a
}

func runnerRequest(a link.Agent, path string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Authorization", "Bearer "+a.Key)
	r.Header.Set(link.PoolHeader, a.Pool)
	r.Header.Set(link.InstanceHeader, a.Instance)
	r.Header.Set(link.GenerationHeader, a.Generation)
	return r
}

func TestRunnerAdmission(t *testing.T) {
	control, svc, a := runnerAllocation(t)
	checkRunnerRefusals(t, svc, a)
	for _, path := range []string{"/_grasp/runtime", "/_grasp/runner", link.RegistrationPath} {
		for _, h := range []http.Handler{control, http.HandlerFunc(svc.BootstrapHandler)} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, runnerRequest(a, path))
			if w.Code != 404 {
				t.Fatal("registration on unrelated listener", path, w.Code)
			}
		}
	}
	for _, path := range []string{"/_grasp/runtime", "/_grasp/runner", "/bootstrap/a", "/api/v1/sandboxes"} {
		w := httptest.NewRecorder()
		svc.RegisterRunner(w, runnerRequest(a, path))
		if w.Code != 404 {
			t.Fatal("unexpected registration route", path, w.Code)
		}
	}
	if err := svc.Stop(t.Context(), a.Instance, 1); err != nil {
		t.Fatal(err)
	}
	checkDeclined(t, svc, runnerRequest(a, link.RegistrationPath))
	if err := svc.StartPrepared(t.Context(), a.Instance, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, svc, a.Instance)
	checkDeclined(t, svc, runnerRequest(a, link.RegistrationPath))
}

func checkRunnerRefusals(t *testing.T, svc *service.SandboxService, a link.Agent) {
	t.Helper()
	for _, change := range []func(*link.Agent){
		func(b *link.Agent) { b.Pool = "other"; b.Key = link.Issue(testPoolKey, b.Pool, b.Instance) },
		func(b *link.Agent) { b.Instance = "missing"; b.Key = link.Issue(testPoolKey, b.Pool, b.Instance) },
		func(b *link.Agent) { b.Instance = ".." },
		func(b *link.Agent) { b.Key = testPoolKey },
		func(b *link.Agent) { b.Key = strings.Repeat("x", 32) },
		func(b *link.Agent) { b.Key = link.Issue(testPoolKey, b.Pool, b.Instance) },
		func(b *link.Agent) { b.Generation = rand.Text() },
		func(b *link.Agent) { b.Generation = "" },
	} {
		b := a
		change(&b)
		checkDeclined(t, svc, runnerRequest(b, link.RegistrationPath))
	}
	r := runnerRequest(a, link.RegistrationPath)
	r.Header.Set("Origin", "https://browser.example")
	checkDeclined(t, svc, r)
	checkDeclined(t, svc, runnerRequest(a, link.RegistrationPath+"?token=x"))
}

func checkDeclined(t *testing.T, svc *service.SandboxService, r *http.Request) {
	t.Helper()
	w := httptest.NewRecorder()
	svc.RegisterRunner(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatal("expected rejection before upgrade", w.Code)
	}
}

func waitRunner(t *testing.T, svc *service.SandboxService, a link.Agent, online bool) {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for svc.RunnerOnline(t.Context(), a.Instance, a.Binding()) != online {
		if time.Now().After(until) {
			t.Fatalf("Runner online did not become %v", online)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func registrationCA(s *httptest.Server) string {
	return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))
}

func serveSession(_ context.Context, l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		_ = link.ServeService(c, func(target link.OpenRequest) (func(net.Conn), func(), error) {
			if target.Service != link.Session {
				return nil, nil, link.ErrService
			}
			return func(c net.Conn) { _, _ = io.Copy(c, c) }, nil, nil
		})
		_ = c.Close()
	}
}

func TestRunnerStreamRequiresCurrentLaunch(t *testing.T) {
	router, svc, a := runnerAllocation(t)
	register := httptest.NewTLSServer(http.HandlerFunc(svc.RegisterRunner))
	defer register.Close()
	control := httptest.NewTLSServer(router)
	defer control.Close()
	a.RootCA = registrationCA(register)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	go func() { _ = a.Run(ctx, "wss"+register.URL[5:]+link.RegistrationPath, serveSession, nil) }()
	waitRunner(t, svc, a, true)
	path := control.URL + "/api/v1/sandboxes/" + a.Instance + link.StreamSuffix
	dial := func(key, binding string, target link.Target) (net.Conn, error) {
		return link.DialService(ctx, control.Client().Transport.(*http.Transport), path, key, binding, target)
	}
	session := link.Target{Service: link.Session}
	for _, tc := range []struct {
		key, binding string
		target       link.Target
	}{
		{a.Key, a.Binding(), session}, {testPoolKey, "stale", session}, {testPoolKey, a.Binding(), link.Target{Service: link.IDE}},
	} {
		if c, err := dial(tc.key, tc.binding, tc.target); err == nil {
			_ = c.Close()
			t.Error("unauthorized or unavailable stream")
		}
	}
	c, err := dial(testPoolKey, a.Binding(), session)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.WriteString(c, "hello"); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hello" {
		t.Fatal("session echo", err)
	}
	if err := svc.Stop(ctx, a.Instance, 1); err != nil {
		t.Fatal(err)
	}
	waitRunner(t, svc, a, false)
	if c, err := dial(testPoolKey, a.Binding(), session); err == nil {
		_ = c.Close()
		t.Fatal("stopped stream")
	}
}
