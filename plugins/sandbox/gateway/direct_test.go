package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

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
	cfg := settings.SandboxConfig{Runners: []settings.RunnerConfig{{ID: "kubernetes", APIKey: key}}}
	t.Setenv("GRASP_GATEWAY_ADDR", peer.Listener.Addr().String())
	client, err := NewConfiguredGatewayClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err = client.waitPeer(t.Context()); err != nil || !client.CanCreate() {
		t.Fatal("direct control unavailable", err)
	}
	if client.guests == nil {
		t.Fatal("runtime registry missing")
	}
	t.Setenv("GRASP_GATEWAY_ADDR", "http://example.invalid:8080")
	if _, err = NewConfiguredGatewayClient(cfg); err == nil {
		t.Fatal("arbitrary URL accepted")
	}
}
