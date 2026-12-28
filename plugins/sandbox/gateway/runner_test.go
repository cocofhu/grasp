package gateway

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/link/linktest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

// Allocate the HTTP listener before constructing the client so the handler
// can use the pool identity without replacing the configured transport.
func testPool(t *testing.T, id string) (*GatewayClient, *httptest.Server) {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	t.Cleanup(server.Close)
	cfg := settings.PoolConfig{ID: id, APIKey: rand.Text() + rand.Text(), ControlURL: "http://" + server.Listener.Addr().String()}
	g, err := NewConfiguredGatewayClient(settings.SandboxConfig{Pools: []settings.PoolConfig{cfg}})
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

// The fixture owns both pool endpoints. Only its WSS listener sees the Runner.
type testGateway struct {
	link.Registry
	endpoint, ca string
}

func startTestGateway(t *testing.T, control *httptest.Server, key string, current func() *link.Agent) *testGateway {
	t.Helper()
	pool := new(testGateway)
	registration := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := current()
		if a == nil || r.URL.Path != link.RegistrationPath || r.Header.Get(link.PoolHeader) != a.Pool || r.Header.Get(link.InstanceHeader) != a.Instance || r.Header.Get(link.GenerationHeader) != a.Generation || r.Header.Get("Authorization") != "Bearer "+a.Key {
			http.Error(w, "denied", 401)
			return
		}
		linktest.Register(&pool.Registry, w, r, a.Binding())
	}))
	t.Cleanup(registration.Close)
	t.Cleanup(pool.Close)
	pool.ca = base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: registration.Certificate().Raw}))
	pool.endpoint = "wss" + registration.URL[5:] + link.RegistrationPath
	next := control.Config.Handler
	control.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "denied", 401)
			return
		}
		if a := current(); a != nil && r.URL.Path == sandboxPath(a.Instance)+link.StreamSuffix {
			link.ServeStream(t.Context(), w, r, a.Binding(), func(open link.OpenRequest) (net.Conn, error) {
				open.Connection = pool.Generation(r.Context(), a.Binding())
				return pool.Request(r.Context(), a.Binding(), open)
			})
			return
		}
		next.ServeHTTP(w, r)
	})
	control.Start()
	return pool
}

func serveTestGuest(ctx context.Context, l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { _ = c.Close() }()
			_ = link.ServeService(c, func(target link.OpenRequest) (func(net.Conn), func(), error) {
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
	guest := link.Agent{Generation: "current", Pool: g.id, Instance: "guest", Key: link.Issue(g.apiKey, g.id, "guest")}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	var pool *testGateway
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
			_ = json.NewEncoder(w).Encode(GWSandbox{RunnerOnline: pool.Connected(guest.Binding()), RuntimeBinding: guest.Binding(), ID: "guest", Labels: map[string]string{gatewayBindingLabel: g.id}, Status: sandboxstate.SandboxGatewayRunning, Endpoints: map[string]string{"ssh": "stale:22"}})
		default:
			http.NotFound(w, r)
		}
	})
	pool = startTestGateway(t, control, g.apiKey, func() *link.Agent { return &guest })
	guest.RootCA = pool.ca
	if err := g.WaitTransportReady(ctx); err != nil {
		t.Fatal(err)
	}
	id := qualifiedGatewayID(g.id, guest.Instance)
	if s, err := g.Get(ctx, id); err != nil || s.Endpoint("ssh") != "" {
		t.Fatal("stale address before registration", err)
	}
	if _, err := g.LiveStatus(ctx, id); err != link.ErrOffline {
		t.Fatal("missing runtime reported running", err)
	}
	go func() { _ = guest.Run(ctx, pool.endpoint, serveTestGuest, nil) }()
	for !pool.Connected(guest.Binding()) {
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
	assertServiceReply(t, c, want)
}

func openTestSSH(t *testing.T, g *GatewayClient, sb *GWSandbox) net.Conn {
	t.Helper()
	if sb.Endpoint("ssh") != "" || sb.Endpoint("ide") != "" || sb.Endpoint("novnc") != "" || sb.Endpoint("cdp") != "" || sb.Endpoint("session") == "" || len(sb.Endpoints) != 1 {
		t.Fatalf("unexpected local endpoints %v", sb.Endpoints)
	}
	c, err := g.openRuntime(t.Context(), sb.ID, sb.RuntimeBinding, link.Target{Service: link.SSH})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func assertServiceReply(t *testing.T, c net.Conn, want link.Target) {
	t.Helper()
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
		{"\x04", GuestActivity{Interaction: true}},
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

func TestRuntimeDataRequiresPoolControl(t *testing.T) {
	g, guest, disconnect := runnerFixture(t)
	id := qualifiedGatewayID(g.id, guest.Instance)
	sb, err := g.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{gw: g}
	for _, port := range []int{-1, 0, 22, 5900, 6080, 6090, 6099, 8744, 8765, 9222, 9223, 17980, 65536, 65536 + 5173} {
		if _, err = m.ApplicationDialer(t.Context(), id, port); err == nil {
			t.Fatalf("published invalid port %d", port)
		}
	}
	app, err := m.ApplicationDialer(t.Context(), id, 5173)
	if err != nil {
		t.Fatal(err)
	}
	assertNamedService(t, sb.Endpoint("session"), link.Target{Service: link.Session})
	for _, service := range []link.Service{link.IDE, link.Terminal} {
		c, err := g.openRuntime(t.Context(), id, sb.RuntimeBinding, link.Target{Service: service})
		if err != nil {
			t.Fatal(err)
		}
		assertServiceReply(t, c, link.Target{Service: service})
	}
	assertServiceReply(t, openTestSSH(t, g, sb), link.Target{Service: link.SSH})
	binding, err := m.Desktop(t.Context(), id)
	if err != nil || binding != guest.Binding() {
		t.Fatalf("desktop launch: %q %v", binding, err)
	}
	browser, err := m.OpenBrowser(t.Context(), id, binding)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceReply(t, browser, link.Target{Service: link.Browser})
	stream, err := m.OpenDesktop(t.Context(), id, binding)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceReply(t, stream, link.Target{Service: link.Desktop})
	conn, err := app(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	assertServiceReply(t, conn, link.Target{Service: link.Application, Port: 5173})
	handle := &Sandbox{ID: id, mgr: m, runtimeBinding: guest.Binding()}
	if busy, err := handle.RuntimeActivity(t.Context()); err != nil || !busy {
		t.Fatal("activity missing", err)
	}
	disconnect()
	if _, err := g.Get(t.Context(), id); err == nil {
		t.Fatal("control remained available via Runtime")
	}
	if _, err := g.openService(t.Context(), guest.Instance, guest.Binding(), link.Target{Service: link.SSH}); err == nil {
		t.Fatal("bypassed offline pool")
	}
	g.bridge.observe(g.bridge.begin(), guest.Instance, "")
	if _, err := handle.RuntimeActivity(t.Context()); err == nil {
		t.Fatal("removed runtime still active")
	}
}
