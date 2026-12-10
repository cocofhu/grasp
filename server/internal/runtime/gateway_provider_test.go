package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/mcp"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func TestWorkflowSandboxCarriesInstallationID(t *testing.T) {
	labels := make(chan map[string]string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request sandbox.GWCreateRequest
		if r.Method == http.MethodPost && json.NewDecoder(r.Body).Decode(&request) == nil {
			labels <- request.Labels
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	const installation = "workflow-installation"
	provider := newBaseACPProvider(mcp.NewHost(newMemStore()), Options{InstallationID: installation, GatewayURL: server.URL}, clicatalog.BackendCursor).(*acpProvider)
	_, err := provider.mgr.Create(t.Context(), sandbox.Spec{Env: map[string]string{sandbox.BridgePasswordEnv: "fixture-secret"}})
	if err == nil {
		t.Fatal("fixture gateway did not stop provisioning")
	}
	select {
	case got := <-labels:
		if got["grasp.managed"] != installation {
			t.Fatalf("workflow sandbox owner = %q", got["grasp.managed"])
		}
	default:
		t.Fatal("workflow sandbox request did not reach the Gateway")
	}
}

func TestProvidersShareConfiguredGateway(t *testing.T) {
	gateway, err := sandbox.NewConfiguredGatewayClient(config.SandboxConfig{GatewayURL: "http://gateway.example.test", GatewayAPIKey: "synthetic-key", GatewayTransport: "gateway"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gateway.Close() })
	registry := NewProviderRegistry(mcp.NewHost(newMemStore()), Options{InstallationID: testInstallationID, Gateway: gateway})
	for backend, provider := range registry.providers {
		acp, ok := provider.(*acpProvider)
		if !ok {
			t.Fatalf("%s has unexpected provider type %T", backend, provider)
		}
		manager, ok := acp.mgr.(*sandbox.Manager)
		if !ok || manager.Gateway() != gateway {
			t.Fatalf("%s lost the configured gateway registry", backend)
		}
	}
}
