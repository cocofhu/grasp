package resident

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/link/linktest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

type projectPool struct {
	cfg      settings.PoolConfig
	guest    link.Agent
	endpoint string
	registry link.Registry
	created  chan string
	mu       sync.Mutex
	requests []string
}

func (p *projectPool) calls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.requests)
}

// httptest's default TLS certificate is shared. Give each origin an
// independent trust anchor so that swapping the two CA files really fails.
func newProjectPool(t *testing.T, id, driver string) *projectPool {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	ca := filepath.Join(t.TempDir(), "pool.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	secret := rand.Text() + rand.Text()
	p := &projectPool{
		cfg:     settings.PoolConfig{ID: id, CAFile: ca, APIKeyEnv: "TEST_POOL_" + id, Profile: id + "-profile"},
		guest:   link.Agent{Generation: "current", Pool: id, Instance: "same", Key: link.Issue(secret, id, "same")},
		created: make(chan string, 2),
	}
	t.Setenv(p.cfg.APIKeyEnv, secret)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := r.Method + " " + r.URL.RequestURI()
		p.mu.Lock()
		p.requests = append(p.requests, call)
		p.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+secret || r.TLS == nil {
			t.Errorf("wrong identity on %s", id)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		sb := gateway.GWSandbox{RunnerOnline: p.registry.Connected(p.guest.Binding()), ID: "same", Status: "running", RuntimeBinding: p.guest.Binding(), Labels: map[string]string{"grasp.gateway.id": id},
			Image: driver, WorkspaceDir: "/root/workspace", EnvKeys: []string{"GRASP_PROJECT_RUNTIME"}}
		switch call {
		case "GET /api/v1/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"version": 2, "driver": driver, "profiles": map[string]any{p.cfg.Profile: map[string]string{"image": driver}}})
		case "POST /api/v1/sandboxes":
			var req gateway.GWCreateRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Labels["grasp.gateway.id"] != id || req.Profile != p.cfg.Profile || req.Env["GRASP_PROJECT_RUNTIME"] != "1" {
				t.Errorf("wrong project create on %s", id)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			p.created <- req.Labels[gateway.CorrelationNameKey()]
			_ = json.NewEncoder(w).Encode(sb)
		case "GET /api/v1/sandboxes/same":
			_ = json.NewEncoder(w).Encode(sb)
		case "POST /api/v1/sandboxes/same/start":
			var opts gateway.GWStartOptions
			if json.NewDecoder(r.Body).Decode(&opts) != nil || opts.RestoreEnv["GRASP_PROJECT_RUNTIME"] != "1" {
				t.Errorf("wrong restore inputs on %s", id)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s on %s", call, id)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	server.StartTLS()
	t.Cleanup(server.Close)
	p.cfg.ControlURL = server.URL
	registration := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(link.PoolHeader) != id || r.Header.Get("Authorization") != "Bearer "+p.guest.Key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		linktest.Register(&p.registry, w, r, p.guest.Binding())
	}))
	t.Cleanup(registration.Close)
	t.Cleanup(p.registry.Close)
	p.endpoint = "wss" + registration.URL[5:] + link.RegistrationPath
	p.guest.RootCA = base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: registration.Certificate().Raw}))
	return p
}

func projectPoolClient(t *testing.T, cfg settings.SandboxConfig) *gateway.GatewayClient {
	t.Helper()
	client, err := gateway.NewConfiguredGatewayClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestAuthorizedProjectPools(t *testing.T) {
	k8s, e2b := newProjectPool(t, "east", "kubernetes"), newProjectPool(t, "west", "e2b")
	cfg := settings.SandboxConfig{DefaultPool: k8s.cfg.ID, Pools: []settings.PoolConfig{k8s.cfg, e2b.cfg}}
	g := projectPoolClient(t, cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	db := newTestDB(t)
	mgr := gateway.NewManager(g, gateway.ManagerOptions{
		InstallationID: sandboxtest.InstallationID, CreateTimeout: 10 * time.Second,
		InjectStore: sandboxrecords.NewBundles(db, databasetest.S3Bucket(t)),
	})
	svc := New(sandboxtest.ResidentStores(db), mgr, nil, nil, Options{BridgeReady: bridgeAlwaysReady}, nil)
	names := startPoolProjects(t, ctx, svc, e2b, k8s)
	checkProjectPoolBindings(t, ctx, mgr, names, k8s, e2b)

	cfg.DefaultPool = e2b.cfg.ID
	next := projectPoolClient(t, cfg)
	checkSwitchedDefault(t, ctx, next, names, k8s, e2b)

	before := len(k8s.calls()) + len(e2b.calls())
	checkRejectedPoolRequests(t, ctx, svc, next, names[k8s])

	// A valid certificate for the sibling is not trusted on either route.
	cfg.Pools[0].CAFile, cfg.Pools[1].CAFile = cfg.Pools[1].CAFile, cfg.Pools[0].CAFile
	wrong := projectPoolClient(t, cfg)
	for _, p := range []*projectPool{k8s, e2b} {
		if _, err := wrong.Get(ctx, names[p]); err == nil || strings.Contains(err.Error(), os.Getenv(p.cfg.APIKeyEnv)) {
			t.Fatal("incorrect trust or credential disclosure")
		}
	}
	if before != len(k8s.calls())+len(e2b.calls()) {
		t.Fatal("invalid selection or trust reached a gateway")
	}
}

func startPoolProjects(t *testing.T, ctx context.Context, svc *Service, pools ...*projectPool) map[*projectPool]string {
	t.Helper()
	settled := make(chan uint, len(pools))
	svc.SetConversationSandboxRecoveredHook(func(id uint) { settled <- id })

	// Start both projects through one service with the same default. Neither
	// guest connects until both allocations are in flight.
	projects := map[*projectPool]uint{}
	for _, p := range pools {
		row, err := svc.ProjectSandboxInPool(ctx, "alice", "project-"+p.cfg.ID, nil, p.cfg.ID)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case name := <-p.created:
			if name != row.Name {
				t.Fatal("reservation reached the wrong pool")
			}
		case <-ctx.Done():
			t.Fatal("missing create for", p.cfg.ID)
		}
		projects[p] = row.ID
	}
	for p := range projects {
		go func() {
			_ = p.guest.Run(ctx, p.endpoint, func(life context.Context, _ net.Listener) { <-life.Done() }, nil)
		}()
	}
	for range projects {
		select {
		case <-settled:
		case <-ctx.Done():
			t.Fatal("allocation did not settle")
		}
	}
	names := map[*projectPool]string{}
	for p, id := range projects {
		row, err := svc.Get(id)
		if err != nil || row.Name != "gw_"+p.cfg.ID+"_c2FtZQ" || row.Status != "running" {
			t.Fatal("missing pool-qualified allocation", p.cfg.ID, err)
		}
		names[p] = row.Name
	}
	return names
}

func checkProjectPoolBindings(t *testing.T, ctx context.Context, mgr *gateway.Manager, names map[*projectPool]string, k8s, e2b *projectPool) {
	t.Helper()
	for _, p := range []*projectPool{k8s, e2b} {
		sb, err := mgr.Gateway().Get(ctx, names[p])
		if err != nil || sb.RuntimeBinding != p.guest.Binding() {
			t.Fatal("misrouted get", err)
		}
	}
	for _, p := range []*projectPool{e2b, k8s} {
		sb, err := mgr.ResumePrepared(ctx, names[p], gateway.Spec{}.ForProject())
		if err != nil || sb.ID != names[p] {
			t.Fatal("misrouted resume", err)
		}
	}
}

func checkSwitchedDefault(t *testing.T, ctx context.Context, next *gateway.GatewayClient, names map[*projectPool]string, pools ...*projectPool) {
	t.Helper()
	for _, p := range pools {
		before := len(p.calls())
		sb, err := next.Get(ctx, names[p])
		if err != nil || sb.RuntimeBinding != p.guest.Binding() {
			t.Fatal("default switch redirected lookup", err)
		}
		if err = next.StartPrepared(ctx, names[p], gateway.GWStartOptions{RestoreEnv: map[string]string{"GRASP_PROJECT_RUNTIME": "1"}}); err != nil {
			t.Fatal(err)
		}
		calls := p.calls()
		if !slices.Equal(calls[before:], []string{"GET /api/v1/sandboxes/same", "POST /api/v1/sandboxes/same/start"}) ||
			strings.Count(strings.Join(calls, "\n"), "POST /api/v1/sandboxes/same/start") != 2 || len(p.created) != 0 {
			t.Fatalf("unexpected calls to %s: %v", p.cfg.ID, calls)
		}
	}
}

func checkRejectedPoolRequests(t *testing.T, ctx context.Context, svc *Service, next *gateway.GatewayClient, eastName string) {
	t.Helper()
	for _, pool := range []string{"", "absent", "west"} {
		if _, err := svc.ProjectSandboxInPool(ctx, "alice", "project-east", nil, pool); err == nil {
			t.Fatal("accepted mismatched pool", pool)
		}
	}
	if _, err := svc.ProjectSandboxInPool(ctx, "alice", "new", nil, "unknown"); err == nil {
		t.Fatal("unknown pool allocated")
	}
	unknown := strings.Replace(eastName, "gw_east_", "gw_unknown_", 1)
	if _, err := next.Get(ctx, unknown); err == nil {
		t.Fatal("unknown pool queried")
	}
	if err := next.StartPrepared(ctx, unknown, gateway.GWStartOptions{}); err == nil {
		t.Fatal("unknown pool resumed")
	}
}
