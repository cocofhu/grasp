package gateway

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

type recordingPool struct {
	cfg    settings.RunnerConfig
	server *httptest.Server
	mu     sync.Mutex
	calls  []string
}

func recordPool(t *testing.T, pool string) *recordingPool {
	t.Helper()
	p := &recordingPool{cfg: settings.RunnerConfig{ID: pool, APIKey: rand.Text() + rand.Text()}}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := r.Method + " " + r.URL.RequestURI()
		p.mu.Lock()
		p.calls = append(p.calls, call)
		p.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+p.cfg.APIKey {
			t.Errorf("wrong identity on %s", pool)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch call {
		case "POST /api/v1/sandboxes":
			var req GWCreateRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Labels[gatewayBindingLabel] != pool || req.Env["PROJECT"] != pool {
				t.Errorf("misrouted create on %s", pool)
			}
		case "GET /api/v1/sandboxes/same":
		case "GET /api/v1/sandboxes/same/status":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "stopped"})
			return
		case "POST /api/v1/sandboxes/same/start":
			var opts GWStartOptions
			if json.NewDecoder(r.Body).Decode(&opts) != nil || opts.RestoreEnv["PROJECT"] != pool {
				t.Errorf("misrouted restore on %s", pool)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		case "DELETE /api/v1/sandboxes/same":
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			t.Errorf("unexpected request on %s: %s", pool, call)
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(GWSandbox{
			ID: "same", Status: "stopped", RuntimeBinding: pool + "-allocation", Labels: map[string]string{gatewayBindingLabel: pool},
		})
	}))
	t.Cleanup(p.server.Close)
	p.cfg.ControlURL = p.server.URL
	return p
}

func (p *recordingPool) checkCalls(t *testing.T) {
	t.Helper()
	want := []string{"POST /api/v1/sandboxes", "GET /api/v1/sandboxes/same",
		"GET /api/v1/sandboxes/same/status", "POST /api/v1/sandboxes/same/start", "DELETE /api/v1/sandboxes/same"}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !slices.Equal(p.calls, want) {
		t.Fatalf("%s received %v, want %v", p.cfg.ID, p.calls, want)
	}
	t.Logf("%s received %v", p.cfg.ID, p.calls)
}

func TestPoolHTTPControlIsolation(t *testing.T) {
	k8s, e2b := recordPool(t, "kubernetes"), recordPool(t, "e2b")
	g, err := NewConfiguredGatewayClient(settings.SandboxConfig{
		DefaultRunner: k8s.cfg.ID, Runners: []settings.RunnerConfig{k8s.cfg, e2b.cfg},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDirectClient(t, g)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ids := map[string]string{}
	for _, pool := range []string{"e2b", "kubernetes"} {
		sb, err := g.Create(ctx, GWCreateRequest{PoolID: pool, Env: map[string]string{"PROJECT": pool}})
		if err != nil || sb.ID != qualifiedGatewayID(pool, "same") {
			t.Fatalf("create in %s: %v", pool, err)
		}
		ids[pool] = sb.ID
	}
	for _, pool := range []string{"kubernetes", "e2b"} {
		sb, err := g.Get(ctx, ids[pool])
		if err != nil || sb.RuntimeBinding != pool+"-allocation" {
			t.Fatalf("lookup in %s: %v", pool, err)
		}
		if status, err := g.LiveStatus(ctx, ids[pool]); err != nil || status != "stopped" {
			t.Fatalf("status in %s: %q %v", pool, status, err)
		}
	}
	for _, pool := range []string{"e2b", "kubernetes"} {
		if err := g.StartPrepared(ctx, ids[pool], GWStartOptions{RestoreEnv: map[string]string{"PROJECT": pool}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, pool := range []string{"kubernetes", "e2b"} {
		if err := g.Destroy(ctx, ids[pool]); err != nil {
			t.Fatal(err)
		}
	}
	k8s.checkCalls(t)
	e2b.checkCalls(t)
	e2b.server.Close()
	for _, pool := range []string{"e2b", "unknown"} {
		checkUnavailableControl(t, ctx, g, pool)
		k8s.checkCalls(t)
		e2b.checkCalls(t)
	}
}

func checkUnavailableControl(t *testing.T, ctx context.Context, g *GatewayClient, pool string) {
	t.Helper()
	id := qualifiedGatewayID(pool, "same")
	_, create := g.Create(ctx, GWCreateRequest{PoolID: pool})
	_, get := g.Get(ctx, id)
	_, status := g.LiveStatus(ctx, id)
	start := g.StartPrepared(ctx, id, GWStartOptions{})
	destroy := g.Destroy(ctx, id)
	for op, err := range map[string]error{"create": create, "get": get, "status": status, "start": start, "destroy": destroy} {
		if err == nil || !strings.Contains(err.Error(), pool) || GatewayRecordMissing(err) {
			t.Errorf("%s on %s: %v", op, pool, err)
		}
	}
}

func TestPoolControlDeadline(t *testing.T) {
	g, peer := testPool(t, "slow")
	peer.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	peer.Start()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := g.Get(ctx, qualifiedGatewayID("slow", "guest"))
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "slow") || strings.Contains(err.Error(), peer.URL) {
		t.Fatalf("missing pool or deadline, or exposed origin: %v", err)
	}
}
