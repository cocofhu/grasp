package gateway

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

// Allocate the HTTP listener before constructing the client so the handler
// can use the pool identity without replacing the configured transport.
func testPool(t *testing.T, id string) (*GatewayClient, *httptest.Server) {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	t.Cleanup(server.Close)
	cfg := settings.RunnerConfig{ID: id, APIKey: rand.Text() + rand.Text(), ControlURL: "http://" + server.Listener.Addr().String()}
	g, err := NewConfiguredGatewayClient(settings.SandboxConfig{Runners: []settings.RunnerConfig{cfg}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return g, server
}

func offlinePool(t *testing.T) *GatewayClient {
	t.Helper()
	g, server := testPool(t, "pool")
	server.Start()
	server.Close()
	return g
}

func TestRetiredRunnerPathReachesNextHandler(t *testing.T) {
	g := offlinePool(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Handler", "application")
		http.NotFound(w, r)
	})
	for _, key := range []string{"", g.apiKey} {
		req := httptest.NewRequest(http.MethodGet, "/_grasp/runner", nil)
		if key != "" {
			req.Header.Set(link.PoolHeader, g.id)
			req.Header.Set("Authorization", "Bearer "+key)
		}
		rec := httptest.NewRecorder()
		g.WithMachineLinks(next).ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || rec.Header().Get("X-Handler") != "application" {
			t.Fatalf("registration path intercepted: %d", rec.Code)
		}
	}
}

func TestRunnerAdmission(t *testing.T) {
	g := offlinePool(t)
	h := g.WithMachineLinks(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(418) }))
	for _, tt := range []struct {
		path, key, instance, origin string
		code                        int
	}{
		{"/proxy/foo//bar", "", "", "", 418},
		{"/_grasp/runner", g.apiKey, "", "https://browser.example", 418},
		{"/_grasp/runner", strings.Repeat("x", 32), "", "", 418},
		{"/_grasp/runner", g.apiKey, "invalid", "", 418},
		{link.RuntimePath, g.apiKey, "", "", 401},
		{link.RuntimePath, link.Issue(g.apiKey, g.id, "guest"), "guest", "https://browser.example", 401},
		{link.RuntimePath, strings.Repeat("x", 32), "guest", "", 401},
		{link.RuntimePath, g.apiKey, "guest", "", 401},
		{link.RuntimePath, g.apiKey, "..", "", 401},
		{link.RuntimePath + "?token=x", g.apiKey, "guest", "", 401},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tt.path, nil)
		req.Header.Set(link.PoolHeader, g.id)
		req.Header.Set("Authorization", "Bearer "+tt.key)
		req.Header.Set(link.InstanceHeader, tt.instance)
		req.Header.Set("Origin", tt.origin)
		h.ServeHTTP(rec, req)
		if rec.Code != tt.code {
			t.Errorf("%s: got %d", tt.path, rec.Code)
		}
	}
}

func serveTestGuest(ctx context.Context, l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { _ = c.Close() }()
			_ = link.ServeService(c, func(target link.Target) (func(net.Conn), func(), error) {
				return func(conn net.Conn) {
					if target.Service == link.Activity {
						_, _ = conn.Write([]byte{1})
						return
					}
					_, _ = fmt.Fprintf(conn, "%d/%d", target.Service, target.Port)
				}, nil, nil
			})
		}()
	}
}

func runnerFixture(t *testing.T) (*GatewayClient, link.Agent, context.CancelFunc) {
	t.Helper()
	g, control := testPool(t, "pool")
	guest := link.Agent{Pool: g.id, Instance: "guest", Key: link.Issue(g.apiKey, g.id, "guest")}
	public := httptest.NewServer(g.WithMachineLinks(http.NotFoundHandler()))
	t.Cleanup(public.Close)
	origins := []string{public.URL}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	control.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+g.apiKey {
			http.Error(w, "denied", 401)
			return
		}
		switch r.URL.Path {
		case "/api/v1/sandboxes/guest/status":
			_, _ = io.WriteString(w, `{"status":"running"}`)
		case "/api/v1/capabilities":
			_ = json.NewEncoder(w).Encode(GatewayInfo{Driver: "docker"})
		case "/api/v1/sandboxes/guest":
			_ = json.NewEncoder(w).Encode(GWSandbox{RuntimeBinding: guest.Binding(), ID: "guest", Labels: map[string]string{gatewayBindingLabel: g.id}, Status: sandboxstate.SandboxGatewayRunning, Endpoints: map[string]string{"ssh": "stale:22"}})
		default:
			http.NotFound(w, r)
		}
	})
	control.Start()
	if err := g.WaitTransportReady(ctx); err != nil {
		t.Fatal(err)
	}
	stale := link.Issue(g.apiKey, g.id, guest.Instance)
	if _, err := g.verifyInstance(ctx, guest.Instance, stale); err == nil {
		t.Fatal("accepted former allocation")
	}
	id := qualifiedGatewayID(g.id, guest.Instance)
	if s, err := g.Get(ctx, id); err != nil || s.Endpoint("ssh") != "" {
		t.Fatal("stale address before registration", err)
	}
	if _, err := g.LiveStatus(ctx, id); err != link.ErrOffline {
		t.Fatal("missing runtime reported running", err)
	}
	go func() { _ = guest.Run(ctx, origins, serveTestGuest, nil) }()
	for !g.guests.Connected(guest.Binding()) {
		if ctx.Err() != nil {
			t.Fatal("guest missing")
		}
		time.Sleep(time.Millisecond * 5)
	}
	return g, guest, control.Close
}

func assertNamedService(t *testing.T, addr string, want link.Target) {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	data, err := io.ReadAll(c)
	if err != nil || string(data) != fmt.Sprintf("%d/%d", want.Service, want.Port) {
		t.Fatalf("service %v: %s %v", want, data, err)
	}
}

func TestGuestActivityWireValues(t *testing.T) {
	for _, tc := range []struct {
		wire string
		want GuestActivity
	}{
		{"\x00", GuestActivity{}},
		{"\x01", GuestActivity{Model: true}},
		{"\x02", GuestActivity{Background: true}},
	} {
		if got, err := readActivity(strings.NewReader(tc.wire)); err != nil || got != tc.want {
			t.Fatalf("activity %q: got %+v, %v", tc.wire, got, err)
		}
	}
	for _, wire := range []string{"", "\x03", "\xff"} {
		if _, err := readActivity(strings.NewReader(wire)); err == nil {
			t.Fatalf("unknown activity %q accepted", wire)
		}
	}
}

func TestRuntimeDataIndependentOfControl(t *testing.T) {
	g, guest, disconnect := runnerFixture(t)
	id := qualifiedGatewayID(g.id, guest.Instance)
	sb, err := g.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{gw: g}
	if _, err = m.HostForPort(t.Context(), id, 22); err == nil {
		t.Fatal("published reserved port")
	}
	app, err := m.HostForPort(t.Context(), id, 5173)
	if err != nil {
		t.Fatal(err)
	}
	disconnect()
	if _, err := g.Get(t.Context(), id); err == nil {
		t.Fatal("control remained available via Runtime")
	}
	for key, kind := range map[string]link.Service{"ssh": link.SSH, "session": link.Session, "ide": link.IDE, "cdp": link.Browser, "novnc": link.Desktop} {
		assertNamedService(t, sb.Endpoint(key), link.Target{Service: kind})
	}
	assertNamedService(t, app, link.Target{Service: link.Application, Port: 5173})
	handle := &Sandbox{ID: id, mgr: m, runtimeBinding: guest.Binding()}
	if busy, err := handle.RuntimeActivity(t.Context()); err != nil || !busy {
		t.Fatal("activity missing", err)
	}
	g.bridge.remove(guest.Instance)
	if _, err := handle.RuntimeActivity(t.Context()); err == nil {
		t.Fatal("removed runtime still active")
	}
}
