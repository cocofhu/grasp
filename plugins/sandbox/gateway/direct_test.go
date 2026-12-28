package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

func closeDirectClient(t *testing.T, client *GatewayClient) {
	t.Helper()
	if err := client.Close(); err != nil {
		t.Errorf("close gateway client: %v", err)
	}
}

func TestDirectControlKeepsRuntimeRegistrationSeparate(t *testing.T) {
	key := strings.Repeat("k", 40)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key || r.URL.Path != "/api/v1/capabilities" {
			t.Error("pool request not authenticated")
			w.WriteHeader(401)
			return
		}
		_, _ = io.WriteString(w, `{"driver":"kubernetes","version":1}`)
	}))
	defer peer.Close()
	cfg := settings.SandboxConfig{Pools: []settings.PoolConfig{{ID: "kubernetes", ControlURL: peer.URL, APIKey: key}}}
	client, err := NewConfiguredGatewayClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDirectClient(t, client)
	if err = client.CheckCreate(t.Context(), "kubernetes"); err != nil {
		t.Fatal("direct control unavailable", err)
	}
	if client.bridge == nil || client.services != client {
		t.Fatal("pool services missing")
	}
	cfg.Pools[0].ControlURL = "http://example.invalid:8080/path"
	if _, err = NewConfiguredGatewayClient(cfg); err == nil {
		t.Fatal("arbitrary URL accepted")
	}
}

func TestControlConfigurationErrorsIdentifyPoolOnly(t *testing.T) {
	const secret = "fixture-private-material-never-disclose"
	const env = "TEST_PRIVATE_GATEWAY_CREDENTIAL"
	invalid := filepath.Join(t.TempDir(), secret)
	if err := os.WriteFile(invalid, []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, url, ca, key string
	}{
		{"absent origin", "", "", secret},
		{"userinfo", "https://user:" + secret + "@gateway.test", "", secret},
		{"invalid URL", "https://" + secret + "%zx", "", secret},
		{"query", "https://gateway.test/?token=" + secret, "", secret},
		{"missing CA", "https://gateway.test", invalid + "-missing", secret},
		{"bad CA", "https://gateway.test", invalid, secret},
		{"plaintext CA", "http://gateway.test", invalid, secret},
		{"missing key", "https://gateway.test", "", ""},
		{"short key", "https://gateway.test", "", "short"},
		{"invalid header", "https://gateway.test", "", secret + "\x01"},
		{"same key", "https://gateway.test", "", strings.Repeat("s", 40)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(env, tc.key)
			cfg := settings.SandboxConfig{DefaultPool: "first", Pools: []settings.PoolConfig{
				{ID: "first", ControlURL: "https://first.test", APIKey: strings.Repeat("s", 40)},
				{ID: "second", ControlURL: tc.url, CAFile: tc.ca, APIKeyEnv: env},
			}}
			g, err := NewConfiguredGatewayClient(cfg)
			if err == nil {
				closeDirectClient(t, g)
				t.Fatal("accepted invalid pool")
			}
			if !strings.Contains(err.Error(), "second") || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), env) || strings.Contains(err.Error(), cfg.Pools[0].APIKey) {
				t.Fatal("missing pool name or leaked configuration")
			}
		})
	}
}

func TestControlFailureDoesNotLeakOrRedirect(t *testing.T) {
	key := strings.Repeat("private", 6)
	var siblingCalls atomic.Int32
	sibling := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siblingCalls.Add(1)
	}))
	defer sibling.Close()
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("wrong identity")
		}
		switch r.URL.Path {
		case "/api/v1/sandboxes":
			var req struct {
				Labels map[string]string
				PoolID string
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Labels[gatewayBindingLabel] != "owner" || req.PoolID != "" {
				t.Error("create accepted an untrusted pool or serialized a routing field")
			}
			w.Header().Set("Location", sibling.URL+"/?token="+key)
			http.Error(w, r.Header.Get("Authorization"), http.StatusTemporaryRedirect)
		case "/api/v1/sandboxes/same":
			_ = json.NewEncoder(w).Encode(GWSandbox{ID: "same", RuntimeBinding: "binding", Labels: map[string]string{gatewayBindingLabel: "sibling"}})
		case "/api/v1/sandboxes/failed":
			_ = json.NewEncoder(w).Encode(GWSandbox{ID: "failed", RuntimeBinding: "binding", Status: "error", Error: "echo " + key, Labels: map[string]string{gatewayBindingLabel: "owner"}})
		default:
			http.Error(w, "echo "+key, http.StatusForbidden)
		}
	}))
	defer peer.Close()
	g, err := NewConfiguredGatewayClient(settings.SandboxConfig{DefaultPool: "sibling", Pools: []settings.PoolConfig{
		{ID: "sibling", ControlURL: sibling.URL, APIKey: strings.Repeat("d", 40)},
		{ID: "owner", ControlURL: peer.URL + "/", APIKey: key},
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDirectClient(t, g)
	ctx := t.Context()
	labels := map[string]string{gatewayBindingLabel: "sibling"}
	_, createErr := g.Create(ctx, GWCreateRequest{PoolID: "owner", Labels: labels})
	_, unknownErr := g.Create(ctx, GWCreateRequest{PoolID: "unknown"})
	id := qualifiedGatewayID("owner", "same")
	_, getErr := g.Get(ctx, id)
	startErr := g.StartPrepared(ctx, id, GWStartOptions{})
	_, failedErr := g.WaitRunning(ctx, qualifiedGatewayID("owner", "failed"), time.Second)
	for _, err := range []error{createErr, unknownErr, getErr, startErr, failedErr} {
		if err == nil || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "Bearer") {
			t.Fatal("operation succeeded unexpectedly or disclosed a credential")
		}
	}
	if siblingCalls.Load() != 0 || labels[gatewayBindingLabel] != "sibling" {
		t.Fatal("request redirected, used default or mutated input")
	}
}
