package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

type routeGateway struct {
	server   *httptest.Server
	mu       sync.Mutex
	requests []string
	records  map[string]GWSandbox
}

func newRouteGateway(t *testing.T, name string) *routeGateway {
	t.Helper()
	f := &routeGateway{records: map[string]GWSandbox{}}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+name {
			http.Error(w, "bad key", 401)
			return
		}
		f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())
		if r.URL.Path == "/api/v1/sandboxes" {
			if r.Method == http.MethodPost {
				var req GWCreateRequest
				if json.NewDecoder(r.Body).Decode(&req) != nil {
					http.Error(w, "body", 400)
					return
				}
				sb := GWSandbox{ID: "same-id", Status: "running", RunnerOnline: true, RuntimeBinding: "launch-" + name, Labels: req.Labels, Endpoints: map[string]string{"session": "192.0.2.1:8765", "5173": name + ":5173"}}
				f.records[sb.ID] = sb
				_ = json.NewEncoder(w).Encode(sb)
				return
			}
			list := []GWSandbox{}
			for _, sb := range f.records {
				list = append(list, sb)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sandboxes": list})
			return
		}
		id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/v1/sandboxes/"), "/")
		sb, ok := f.records[id]
		if !ok {
			http.Error(w, "missing", 404)
			return
		}
		switch {
		case action == "logs":
			_ = json.NewEncoder(w).Encode(map[string]string{"content": name})
		case action == "status":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "running"})
		case r.Method == http.MethodDelete:
			delete(f.records, id)
			w.WriteHeader(204)
		default:
			_ = json.NewEncoder(w).Encode(sb)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

type poolApplication struct {
	fixtureServices
	pool string
}

func (p *poolApplication) OpenStream(_ context.Context, native, binding string, target link.Target) (net.Conn, error) {
	if native != "same-id" || binding != "launch-"+p.pool || target != (link.Target{Service: link.Application, Port: 5173}) {
		return nil, link.ErrService
	}
	client, server := net.Pipe()
	go func() {
		defer func() { _ = server.Close() }()
		_, _ = fmt.Fprintf(server, "%s:%d", p.pool, target.Port)
	}()
	return client, nil
}

func TestNamedGatewayBindingSurvivesDefaultSwitchAndRestart(t *testing.T) {
	docker, e2b := newRouteGateway(t, "docker"), newRouteGateway(t, "e2b")
	build := func(selected string) *GatewayClient {
		clients := map[string]*GatewayClient{}
		for id, f := range map[string]*routeGateway{"docker": docker, "e2b": e2b} {
			c := fixturePoolClient(f.server.URL, id)
			c.id = id
			c.services = &poolApplication{pool: id}
			c.pools = clients
			clients[id] = c
		}
		return clients[selected]
	}
	g := build("e2b")
	t.Cleanup(func() { _ = g.Close() })
	ctx := context.Background()
	labels := map[string]string{"run": "same-run"}
	old, err := g.Create(ctx, GWCreateRequest{Labels: labels})
	if err != nil {
		t.Fatal(err)
	}
	if len(labels) != 1 || old.ID != qualifiedGatewayID("e2b", "same-id") {
		t.Fatalf("binding or input mutated: %+v, %v", old, labels)
	}
	// Restart with a new default and retain the prior stable connection entry.
	g2 := build("docker")
	t.Cleanup(func() { _ = g2.Close() })
	current, err := g2.Create(ctx, GWCreateRequest{})
	if err != nil || current.ID == old.ID {
		t.Fatalf("same provider IDs collided: %+v %v", current, err)
	}
	for _, id := range []string{old.ID, current.ID} {
		checkBoundLifecycle(t, ctx, g2, id)
	}
	for id, want := range map[string]string{old.ID: "e2b", current.ID: "docker"} {
		if logs, err := g2.Logs(ctx, id, 12); err != nil || logs != want {
			t.Fatalf("logs: %s %v", logs, err)
		}
		checkBoundApplication(t, ctx, g2, id, want)
	}
	list, err := g2.List(ctx, "run:same-run")
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	for _, f := range []*routeGateway{docker, e2b} {
		f.mu.Lock()
		for _, request := range f.requests {
			if strings.Contains(request, gatewayIDPrefix) {
				t.Errorf("qualified ID escaped into provider request: %s", request)
			}
		}
		f.mu.Unlock()
	}
	for _, id := range []string{old.ID, current.ID} {
		if err := g2.Destroy(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := g2.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("destroy: %v %v", list, err)
	}
}

func checkBoundApplication(t *testing.T, ctx context.Context, g2 *GatewayClient, id, want string) {
	t.Helper()
	mgr := NewManager(g2, ManagerOptions{InstallationID: testInstallationID})
	dial, err := mgr.ApplicationDialer(ctx, id, 5173)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(conn)
	_ = conn.Close()
	if err != nil || string(got) != want+":5173" {
		t.Fatalf("wrong application stream for %s: %q %v", want, got, err)
	}
}

func checkBoundLifecycle(t *testing.T, ctx context.Context, g2 *GatewayClient, id string) {
	t.Helper()
	if _, err := g2.Get(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := g2.Stop(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	if err := g2.StartPrepared(ctx, id, GWStartOptions{BootstrapScript: "fixture"}); err != nil {
		t.Fatal(err)
	}
	if err := g2.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if status, err := g2.LiveStatus(ctx, id); err != nil || status != "running" {
		t.Fatalf("status: %s %v", status, err)
	}
}

func TestGatewayBindingsFailClosed(t *testing.T) {
	f := newRouteGateway(t, "primary")
	g := fixturePoolClient(f.server.URL, "primary")
	for _, id := range []string{"missing-binding", "gw_bad", "gw_e2b_%%", qualifiedGatewayID("removed", "same-id"), qualifiedGatewayID("e2b", "../other"), qualifiedGatewayID("e2b", "")} {
		if _, err := g.Get(context.Background(), id); err == nil {
			t.Fatalf("accepted binding %s", id)
		}
		if err := g.Stop(context.Background(), id, 1); err == nil {
			t.Fatalf("routed binding %s", id)
		}

	}
	if len(f.requests) != 0 {
		t.Fatalf("fallback network calls: %v", f.requests)
	}
	for _, invalid := range []string{"%zz", qualifiedGatewayID("local", "same-id") + "/logs", qualifiedGatewayID("local", "same-id") + "?extra"} {
		if _, err := g.Logs(t.Context(), invalid, 1); err == nil {
			t.Fatal("invalid ID or URL escape accepted", invalid)
		}
	}
	if len(f.requests) != 0 {
		t.Fatal("malformed ID reached a pool")
	}
}

func TestGatewayListRejectsUnboundAndIncompleteResults(t *testing.T) {
	f := newRouteGateway(t, "key")
	cfg := settings.SandboxConfig{Pools: []settings.PoolConfig{{ID: "docker", ControlURL: f.server.URL}}}
	g := fixturePoolClient(f.server.URL, "key")
	g.id = "docker"
	g.pools = map[string]*GatewayClient{g.id: g}
	if _, err := g.Create(context.Background(), GWCreateRequest{}); err != nil {
		t.Fatal(err)
	}
	list, err := g.List(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("bound list: %v %v", list, err)
	}
	f.mu.Lock()
	f.records["wrong"] = GWSandbox{ID: "wrong", Labels: map[string]string{gatewayBindingLabel: "removed"}}
	f.mu.Unlock()
	if _, err := g.List(context.Background()); err == nil {
		t.Fatal("unknown list owner accepted")
	}
	f.server.Close()
	if list, err := g.List(context.Background()); err == nil || list != nil {
		t.Fatalf("partial list accepted: %v %v", list, err)
	}
	if _, err := NewConfiguredGatewayClient(settings.SandboxConfig{}); err == nil {
		t.Fatal("bad config accepted")
	}
	cfg.Pools[0].APIKey = ""
	cfg.Pools[0].APIKeyEnv = "GRASP_TEST_MISSING_GATEWAY_KEY"
	t.Setenv("GRASP_TEST_MISSING_GATEWAY_KEY", "")
	if _, err := NewConfiguredGatewayClient(cfg); err == nil || strings.Contains(fmt.Sprint(err), "Bearer") {
		t.Fatalf("missing env key: %v", err)
	}
}

func TestCapabilitiesDoNotRetryMissingDiscovery(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; http.NotFound(w, r) }))
	defer srv.Close()
	if _, err := fixturePoolClient(srv.URL, "key").Capabilities(t.Context()); err == nil || calls != 1 {
		t.Fatalf("discovery calls=%d error=%v", calls, err)
	}
}

func TestCapabilitiesDoNotMaskAuthenticationFailures(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	if _, err := fixturePoolClient(server.URL, "wrong").Capabilities(context.Background()); err == nil || calls != 1 {
		t.Fatalf("auth failure masked: calls=%d err=%v", calls, err)
	}
}

func TestCapabilitiesFollowDefaultPoolForCreates(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"driver":"docker"}`))
	}))
	t.Cleanup(primary.Close)
	named := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":2,"driver":"e2b","defaultImage":"universal-sandbox:e2b"}`))
	}))
	t.Cleanup(named.Close)
	g := fixturePoolClient(named.URL, "key")
	other := fixturePoolClient(primary.URL, "")
	g.id, other.id = "e2b", "docker"
	g.pools = map[string]*GatewayClient{"e2b": g, "docker": other}
	info, err := g.Capabilities(context.Background())
	if err != nil || info.DefaultImage != "universal-sandbox:e2b" {
		t.Fatalf("capabilities = %+v, %v", info, err)
	}
	if creation, existing := g.knownDriver(""), g.knownDriver(qualifiedGatewayID("docker", "test")); creation != DriverE2B || existing != DriverUnset {
		t.Fatalf("drivers before primary discovery: new = %q, primary = %q", creation, existing)
	}
	g.DiscoverDrivers(context.Background())
	if creation, existing := g.knownDriver(""), g.knownDriver(qualifiedGatewayID("docker", "test")); creation != DriverE2B || existing != DriverDocker {
		t.Fatalf("drivers after primary discovery: new = %q, primary = %q", creation, existing)
	}
	if got := g.knownDriver(qualifiedGatewayID("e2b", "named-sandbox")); got != DriverE2B {
		t.Fatalf("named sandbox driver = %q", got)
	}
}
