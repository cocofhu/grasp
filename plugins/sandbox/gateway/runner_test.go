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

// Keep the registration protocol tests independent of production HTTP(S)
// configuration. Only these tests dial the registered control stream.
func registrationFixture(cfg settings.SandboxConfig) (*GatewayClient, error) {
	for i := range cfg.Runners {
		cfg.Runners[i].ControlURL = "http://runner.invalid"
	}
	g, err := NewConfiguredGatewayClient(cfg)
	if err != nil {
		return nil, err
	}
	for _, client := range g.runners {
		client.direct = false
		client.http.Transport = &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return client.control.Open(ctx, client.id)
			},
		}
	}
	return g, nil
}

func poolClient(t *testing.T) *GatewayClient {
	t.Helper()
	key := rand.Text() + rand.Text()
	g, err := registrationFixture(settings.SandboxConfig{Runners: []settings.RunnerConfig{{ID: "pool", APIKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return g
}

func TestRunnerAdmission(t *testing.T) {
	g := poolClient(t)
	h := g.WithMachineLinks(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(418) }))
	for _, tt := range []struct {
		path, key, instance, origin string
		code                        int
	}{
		{"/proxy/foo//bar", "", "", "", 418},
		{link.RunnerPath, g.apiKey, "", "https://browser.example", 401},
		{link.RunnerPath, strings.Repeat("x", 32), "", "", 401},
		{link.RunnerPath, g.apiKey, "invalid", "", 401},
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
	g := poolClient(t)
	guest := link.Agent{Pool: g.id, Instance: "guest", Key: link.Issue(g.apiKey, g.id, "guest")}
	public := httptest.NewServer(g.WithMachineLinks(http.NotFoundHandler()))
	t.Cleanup(public.Close)
	origins := []string{public.URL}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	control, stop := context.WithCancel(ctx)
	t.Cleanup(stop)
	runner := link.Agent{Pool: g.id, Key: g.apiKey}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	go func() {
		_ = runner.Run(control, origins, func(_ context.Context, l net.Listener) { _ = http.Serve(l, api) }, nil)
	}()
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
	return g, guest, stop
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
