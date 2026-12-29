//go:build e2ereal

package e2e

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	cataloghttp "github.com/cocofhu/grasp/plugins/agent/catalog/httpapi"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	modelconfighttp "github.com/cocofhu/grasp/plugins/agent/modelconfig/httpapi"
	"github.com/cocofhu/grasp/plugins/agent/onboarding"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

func TestRestartReattachComposeReadsOnlyStdout(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nprintf 'fixture stdout\\n'\nprintf 'fixture diagnostic\\n' >&2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := &stack{t: t, root: dir, env: os.Environ()}
	if got := s.compose("exec", "-T", "grasp", "/app/grasp-server", "setup-code"); got != "fixture stdout\n" {
		t.Fatalf("compose stdout = %q", got)
	}
}

// TestRestartReattachOnboardingContract drives the real restart fixture through current
// HTTP handlers and persistence without Docker or a real model API key.
func TestRestartReattachOnboardingContract(t *testing.T) {
	t.Setenv(crypto.SecretsKeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("k"), 32)))
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "restart.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	shared := agentcatalogtest.NewShared(t.TempDir())
	credentials := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	catalog := modelconfig.New(db, lifecycle.NewConnectionWriter(db))
	connections, configurations := catalog.Connections, catalog.Configurations
	agents := agentcatalogtest.NewWithOptions(t.TempDir(), agentcatalogtest.Options{ValidateModelBinding: func(backend string, binding *modelrouting.AgentBinding) error {
		_, err := connections.ResolveConfiguration(backend, *binding)
		return err
	}})
	h := &handlers.Handlers{
		Credentials:         credentials,
		ModelConnections:    connections,
		ModelConfigurations: configurations,
		Onboarding:          onboarding.New(agents, shared, onboarding.NewModelSelection(configurations, connections.ResolveConfiguration)),
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/api/installation/credentials", h.CreateCredential)
	modelconfighttp.Register(router.Group("/api"), h.ModelConfigRouteConfig())
	router.POST("/api/installation/bootstrap-onboarding", h.BootstrapOnboarding)
	agentRoutes := cataloghttp.Handlers{Catalog: agents, Transport: h.CatalogTransport()}
	router.GET("/api/agents/:name", agentRoutes.GetAgent)
	router.PUT("/api/agents/:name", agentRoutes.SaveAgent)

	// A rejected old request proves the test is using the new onboarding
	// contract rather than a permissive stand-in for the production API.
	old := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/installation/bootstrap-onboarding", strings.NewReader(`{"acpBackend":"opencode","apiKey":"old-key","openCodeProvider":"deepseek","openCodeModel":"deepseek-chat"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(old, req)
	if old.Code != http.StatusBadRequest || !strings.Contains(old.Body.String(), "modelConfigurationId is required") {
		t.Fatalf("old bootstrap request was not rejected: %d", old.Code)
	}
	if roster, listErr := agents.List(); listErr != nil || len(roster) != 0 {
		t.Fatal("rejected bootstrap created partial resources")
	}

	type recordedRequest struct {
		method, path string
		body         []byte
	}
	var mu sync.Mutex
	var requests []recordedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "cannot read request", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		mu.Lock()
		requests = append(requests, recordedRequest{method: r.Method, path: r.URL.Path, body: body})
		mu.Unlock()
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	s := &stack{t: t, api: server.URL, client: server.Client()}
	const secret = "restart-fixture-secret-never-in-model-or-agent"
	const model = "deepseek-fixture-raw-model"
	s.onboard(restartModel{apiKey: secret, provider: "deepseek", baseURL: "https://api.deepseek.com/v1", id: model})

	mu.Lock()
	seen := append([]recordedRequest(nil), requests...)
	mu.Unlock()
	want := []string{
		"POST /api/installation/credentials", "POST /api/installation/model-connections",
		"POST /api/installation/model-configurations", "POST /api/installation/bootstrap-onboarding",
		"GET /api/agents/Assistant",
	}
	var actual []string
	for i, request := range seen {
		actual = append(actual, request.method+" "+request.path)
		if bytes.Contains(request.body, []byte(secret)) != (i == 0) {
			t.Errorf("request %d has incorrect secret placement", i)
		}
		if i > 0 {
			var body map[string]any
			if len(request.body) != 0 {
				if err := json.Unmarshal(request.body, &body); err != nil {
					t.Fatal(err)
				}
			}
			for _, key := range []string{"agents", "apiKey", "openCodeProvider", "openCodeModel", "aiCredentialId", "openCodeCredentialId"} {
				if _, exists := body[key]; exists {
					t.Errorf("request %d still sends removed field %s", i, key)
				}
			}
		}
	}
	if !reflect.DeepEqual(actual, want) {
		t.Fatalf("fixture requests = %v, want %v", actual, want)
	}
	models, err := configurations.List()
	if err != nil || len(models) != 1 {
		t.Fatalf("saved model configurations: %d, error: %v", len(models), err)
	}
	configuration := models[0]
	connection, err := connections.Get(configuration.Binding.ConnectionID)
	if err != nil {
		t.Fatal(err)
	}
	if configuration.Backend != "opencode" || configuration.Binding.Kind != "connection" || configuration.Binding.ModelID != model {
		t.Fatal("fixture did not persist the selected coding tool and raw model ID")
	}
	if connection.Protocol != modelrouting.ProtocolChat || connection.ProviderID != "deepseek" || connection.BaseURL != "https://api.deepseek.com/v1" || connection.Auth.Scheme != "bearer" || len(connection.Models) != 1 || connection.Models[0].ID != model {
		t.Fatal("fixture did not persist the explicit DeepSeek Chat service")
	}
	if roster, listErr := agents.List(); listErr != nil || len(roster) != 1 {
		t.Fatalf("expected just the Assistant, got %v (%v)", roster, listErr)
	}
	name := "Assistant"
	agent, ok := agents.Get(name)
	if !ok || agent.ModelBinding == nil {
		t.Fatalf("Agent %s was not configured", name)
	}
	if agent.ModelBinding.Kind != "configuration" || agent.ModelBinding.ConfigurationID != configuration.ID {
		t.Fatalf("Agent %s does not reference the saved configuration", name)
	}
	resolved, err := connections.ResolveConfiguration(string(agent.AcpBackend), *agent.ModelBinding)
	if err != nil || resolved.Secret != secret || resolved.CredentialID != connection.CredentialID {
		t.Fatalf("Agent %s model credential could not be resolved", name)
	}
	encoded, err := json.Marshal([]any{configuration, connection, agent, shared.Get(), resolved})
	if err != nil || bytes.Contains(encoded, []byte(secret)) {
		t.Fatal("saved model, Agent or resolved JSON exposed the model secret")
	}
}
