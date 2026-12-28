package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/plugins/agent/opencodecatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/http/router"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	preview "github.com/cocofhu/grasp/plugins/preview"
	previewsettings "github.com/cocofhu/grasp/plugins/preview/settings"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

const (
	modelConnectionPath    = "/api/installation/model-connections"
	modelConfigurationPath = "/api/installation/model-configurations"
)

func newModelconfigHTTPHarness(t *testing.T) *harness {
	t.Helper()
	setSecretsKey(t)
	hn := newHarness(t)
	enableAdmin(t, hn.db)
	hn.cookie = hn.login(t)
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	hn.db = hn.db.Session(&gorm.Session{NowFunc: func() time.Time { return stamp }})
	hn.h.Credentials = lifecycletest.NewCredentialService(hn.db, modelconfig.DeleteConnectionsForCredential)
	hn.h.ModelConnections = lifecycletest.NewConnections(hn.db)
	hn.h.ModelConfigurations = modelcatalog.NewConfigurations(hn.db)
	hn.r = router.RouteInputs{}.Router(hn.h, nil)
	return hn
}

func TestConcurrentModelUpdatesReturnConflict(t *testing.T) {
	hn := newModelconfigHTTPHarness(t)
	connections, configurations, _, connection, configuration := lifecycletest.ModelConfigurationFixture(t, hn.db)
	// Commit a second request between the handler's read and conditional write.
	var updating atomic.Bool
	if err := hn.db.Callback().Query().After("gorm:query").Register("test:concurrent-model-update", func(tx *gorm.DB) {
		if updating.Swap(true) {
			return
		}
		defer updating.Store(false)
		var err error
		switch tx.Statement.Dest.(type) {
		case *modelconfigtest.Connection:
			_, err = connections.Update(connection.ID, connection)
		case *modelconfigtest.Configuration:
			_, err = configurations.Update(configuration.ID, configuration)
		}
		if err != nil {
			_ = tx.AddError(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPut, modelConnectionPath + "/" + connection.ID, connection},
		{http.MethodPatch, modelConnectionPath + "/" + connection.ID, connection},
		{http.MethodPut, modelConfigurationPath + "/" + configuration.ID, configuration},
	} {
		resp := hn.do(tc.method, tc.path, tc.body)
		if resp.Code != http.StatusConflict {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, resp.Code, resp.Body)
		}
	}
}

func TestM4ModelconfigInstallationHTTPContract(t *testing.T) {
	hn := newModelconfigHTTPHarness(t)
	wire := newM4HTTPContract(t, hn)
	const privateKey = "model-config-contract-private-key"
	modelKey, err := hn.h.Credentials.Create(credentialapi.CredentialInput{
		Purpose: "model_api", Issuer: "custom", Name: "Discovery key", Value: privateKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	toolKey, err := hn.h.Credentials.Create(credentialapi.CredentialInput{
		Purpose: "tool_auth", ToolID: "cursor", Name: "Cursor key", Value: privateKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	var discoveryFail atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer "+privateKey {
			t.Error("discovery did not use the saved credential and endpoint")
		}
		if discoveryFail.Load() {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"` + privateKey + `"}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"vendor/discovered","name":"Discovered model","context_window":512,"capabilities":{"vision":true}}]}`))
	}))
	t.Cleanup(upstream.Close)
	wire.record("connections_no_session", hn.doWithCookie(http.MethodGet, modelConnectionPath, nil, ""), http.StatusUnauthorized)
	wire.record("configurations_no_session", hn.doWithCookie(http.MethodGet, modelConfigurationPath, nil, ""), http.StatusUnauthorized)
	wire.request("connection_empty", http.MethodGet, modelConnectionPath, nil, http.StatusOK)
	wire.request("connection_bad_payload", http.MethodPost, modelConnectionPath, map[string]any{"name": true}, http.StatusBadRequest)
	connection := modelrouting.Connection{Name: " Discovery ", ProviderID: "custom", Protocol: modelrouting.ProtocolChat,
		BaseURL: upstream.URL + "/v1/", CredentialID: modelKey.ID, Models: []modelrouting.Model{{ID: " vendor/kept ", Name: "Kept"}}}
	created := wire.request("connection_create", http.MethodPost, modelConnectionPath, connection, http.StatusCreated).(map[string]any)
	connectionID := modelconfigID(t, created, "conn-")
	connectionPath := modelConnectionPath + "/" + connectionID
	wire.request("connection_get", http.MethodGet, connectionPath, nil, http.StatusOK)
	connection.Name = "Edited"
	wire.request("connection_put", http.MethodPut, connectionPath, connection, http.StatusOK)
	connection.Name = "Patched"
	wire.request("connection_patch", http.MethodPatch, connectionPath, connection, http.StatusOK)
	before, err := hn.h.ModelConnections.Get(connectionID)
	if err != nil {
		t.Fatal(err)
	}
	wire.request("discovery_success", http.MethodGet, connectionPath+"/models", nil, http.StatusOK)
	discoveryFail.Store(true)
	wire.request("discovery_failure", http.MethodGet, connectionPath+"/models", nil, http.StatusBadGateway)
	if after, err := hn.h.ModelConnections.Get(connectionID); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("discovery changed the saved connection: %+v, %v", after, err)
	}
	wire.request("discovery_missing", http.MethodGet, modelConnectionPath+"/missing/models", nil, http.StatusNotFound)
	wire.request("connection_list", http.MethodGet, modelConnectionPath, nil, http.StatusOK)

	wire.request("configuration_empty", http.MethodGet, modelConfigurationPath, nil, http.StatusOK)
	configuration := modelrouting.Configuration{Name: " Cursor default ", Backend: clicatalog.BackendCursor,
		Binding: modelrouting.Binding{Kind: modelrouting.BindingPlatform, CredentialID: toolKey.ID, ModelID: "auto"}}
	saved := wire.request("configuration_create", http.MethodPost, modelConfigurationPath, configuration, http.StatusCreated).(map[string]any)
	configurationID := modelconfigID(t, saved, "model-")
	configurationPath := modelConfigurationPath + "/" + configurationID
	wire.request("configuration_get", http.MethodGet, configurationPath, nil, http.StatusOK)
	configuration.Name = "Cursor edited"
	wire.request("configuration_put", http.MethodPut, configurationPath, configuration, http.StatusOK)
	configuration.Backend = clicatalog.BackendTrae
	wire.request("configuration_tool_immutable", http.MethodPut, configurationPath, configuration, http.StatusBadRequest)
	configuration.Backend = clicatalog.BackendCursor
	if err := hn.h.Credentials.Clear(toolKey.ID); err != nil {
		t.Fatal(err)
	}
	configuration.State = modelrouting.RoutingDisabled
	wire.request("configuration_disable_with_cleared_key", http.MethodPut, configurationPath, configuration, http.StatusOK)
	configuration.State = modelrouting.RoutingActive
	wire.request("configuration_reenable_with_cleared_key", http.MethodPut, configurationPath, configuration, http.StatusBadRequest)
	wire.request("configuration_list", http.MethodGet, modelConfigurationPath, nil, http.StatusOK)
	wire.request("configuration_delete", http.MethodDelete, configurationPath, nil, http.StatusOK)
	wire.request("configuration_delete_missing", http.MethodDelete, configurationPath, nil, http.StatusNotFound)
	wire.request("connection_delete", http.MethodDelete, connectionPath, nil, http.StatusOK)
	wire.request("connection_get_deleted", http.MethodGet, connectionPath, nil, http.StatusNotFound)

	assertModelconfigMetadataOnly(t, wire, privateKey)
	replacements := map[string]string{
		connectionID: "<connection-id>", configurationID: "<configuration-id>",
		modelKey.ID: "<model-key-id>", toolKey.ID: "<tool-key-id>", upstream.URL + "/v1": "<model-endpoint>/v1",
	}
	for _, response := range wire.responses {
		normalizeModelconfigFields(response.Body, replacements)
	}
	wire.assertGolden("modelconfig_installation_m4_contract.json")
}

func modelconfigID(t *testing.T, body map[string]any, prefix string) string {
	t.Helper()
	id, _ := body["id"].(string)
	if !strings.HasPrefix(id, prefix) || len(id) != len(prefix)+12 {
		t.Fatalf("created %s ID = %q", prefix, id)
	}
	return id
}

func normalizeModelconfigFields(value any, replacements map[string]string) {
	switch value := value.(type) {
	case []any:
		for _, element := range value {
			normalizeModelconfigFields(element, replacements)
		}
	case map[string]any:
		for key, field := range value {
			if raw, ok := field.(string); ok {
				if replacement, found := replacements[raw]; found {
					value[key] = replacement
				}
			} else {
				normalizeModelconfigFields(field, replacements)
			}
		}
	}
}

func assertModelconfigMetadataOnly(t *testing.T, wire *m4HTTPContract, private ...string) {
	t.Helper()
	for name, response := range wire.responses {
		body, err := json.Marshal(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range private {
			if strings.Contains(string(body), value) {
				t.Fatalf("%s exposed a private fixture value", name)
			}
		}
	}
}

func TestM4ModelconfigCatalogHTTPContract(t *testing.T) {
	hn := newModelconfigHTTPHarness(t)
	wire := newM4HTTPContract(t, hn)
	const providers = "/api/opencode/providers"
	const backend = "/api/acp-backends/"
	wire.request("capabilities", http.MethodGet, "/api/installation/tool-capabilities", nil, http.StatusOK)
	wire.request("cli_unknown", http.MethodGet, backend+"missing/models", nil, http.StatusOK)
	wire.request("cli_unconfigured", http.MethodGet, backend+"opencode/models", nil, http.StatusOK)
	wire.request("providers_unconfigured", http.MethodGet, providers, nil, http.StatusServiceUnavailable)
	wire.request("provider_unconfigured", http.MethodGet, providers+"/missing/models", nil, http.StatusServiceUnavailable)
	fixture := `{"opencode":{"models":{"zen-one":{"name":"Zen one"}}},"opencode-go":{"models":{"go-one":{"name":"Go one"}}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(fixture)) }))
	t.Cleanup(server.Close)
	hn.h.OpenCodeCatalog = opencodecatalog.New(server.URL)
	start := time.Now()
	listed := wire.request("providers", http.MethodGet, providers, nil, http.StatusOK).(map[string]any)
	stamp, err := time.Parse(time.RFC3339Nano, listed["fetchedAt"].(string))
	if err != nil || stamp.Before(start) || stamp.After(time.Now()) {
		t.Fatalf("fetchedAt %v, request started %s", listed["fetchedAt"], start)
	}
	listed["fetchedAt"] = "<catalog-fetch-time>"
	wire.request("provider_models", http.MethodGet, providers+"/opencode-go/models", nil, http.StatusOK)
	wire.request("provider_unknown", http.MethodGet, providers+"/missing/models", nil, http.StatusOK)
	wire.request("cli_zen_go", http.MethodGet, backend+"opencode/models?site=intl", nil, http.StatusOK)
	failure := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	t.Cleanup(failure.Close)
	hn.h.OpenCodeCatalog = opencodecatalog.New(failure.URL)
	wire.request("providers_failure", http.MethodGet, providers, nil, http.StatusBadGateway)
	wire.request("provider_failure", http.MethodGet, providers+"/opencode/models", nil, http.StatusBadGateway)
	wire.request("cli_failure", http.MethodGet, backend+"opencode/models", nil, http.StatusBadGateway)
	wire.assertGolden("modelconfig_catalog_m4_contract.json")
}

func TestM4ModelconfigSharedCatalogHTTPContract(t *testing.T) {
	hn := newModelconfigHTTPHarness(t)
	wire := newM4HTTPContract(t, hn)
	const visitWireAgent, visitWireGroup = "visit-planner", "visit-official"
	seedM4HTTPRows(t, hn, &modelconfigtest.Configuration{ID: visitWireGroup, Name: "Visit official", State: modelrouting.RoutingActive, Backend: clicatalog.BackendCodex, Binding: modelrouting.Binding{Kind: modelrouting.BindingPlatform, CredentialID: "fixture-key", ModelID: "gpt-6.2-sol", AuxiliaryModelIDs: []string{"gpt-6.2-astra"}}})
	hn.h.Preview = hn.agentPreview()
	const conversationID = "model-catalog-conversation"
	project := "catalog-project"
	if err := hn.agents.Save(agentapi.Agent{Name: visitWireAgent, AcpBackend: clicatalog.BackendCodex,
		Capabilities: testPreviewCaps, ModelBinding: modelrouting.ConfigurationReference(visitWireGroup),
	}); err != nil {
		t.Fatal(err)
	}
	const bridgePassword = "contract-bridge-password"
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/login" {
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["password"] != bridgePassword {
				t.Error("bridge did not use the sandbox password")
			}
			http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "contract-session"})
			return
		}
		if r.URL.Path != "/api/models" || r.URL.Query().Get("chat") != "default" {
			t.Errorf("unexpected bridge request: %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"configured":true,"default":"fixture-primary","models":[{"id":"fixture-primary","name":"Fixture model","reasoningEfforts":["high"],"serviceTiers":["fast"]}]}`))
	}))
	t.Cleanup(bridge.Close)
	hn.fg.SeedSession("catalog-conversation-sandbox", bridge.Listener.Addr().String())
	sandbox := sandboxschema.Sandbox{Name: sandboxtest.LocalID("catalog-conversation-sandbox"), ProjectID: project, ProjectOwner: "admin",
		Status:      sandboxstate.SandboxStatusRunning,
		SupportsACP: true, Token: bridgePassword}
	seedM4HTTPRows(t, hn, &sandbox)
	seedM4HTTPRows(t, hn, &conversationschema.Conversation{ID: conversationID, ProjectID: project, SpaceID: "root", UserID: "admin", AgentName: visitWireAgent,
		SandboxID: sandbox.ID, Status: sessionstate.Running})

	preview := hn.h.Preview.(*preview.Service)
	if err := preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{
		SessionID: conversationID, Port: 18080, ProxyURL: "/preview/" + conversationID + "/18080/", SandboxName: sandbox.Name,
		Healthy: true, ExposeStrategy: previewsettings.StrategySubdomain, ExposeKey: embedKey,
	}); err != nil {
		t.Fatal(err)
	}
	conversationPath := "/embed-api/conversations/" + conversationID + "/model-catalog"
	if !embedSelected() {
		assertEmbedRouteAbsent(t, hn.doEmbed(http.MethodGet, conversationPath, nil, nil), conversationPath)
		return
	}
	issued := hn.do(http.MethodPost, "/api/conversations/"+conversationID+"/embed-ticket", nil)
	if issued.Code != http.StatusOK {
		t.Fatalf("issue Conversation embed token: %d %s", issued.Code, issued.Body)
	}
	conversationToken := redeem(t, hn, parseJSON(t, issued)["ticket"].(string))["token"].(string)
	wire.record("conversation_owner", hn.doEmbed(http.MethodGet, conversationPath, nil, bearerHeader(conversationToken)), http.StatusOK)
	wire.record("conversation_wrong_token_kind", hn.doEmbed(http.MethodGet, conversationPath, nil, bearerHeader(parseJSON(t, issued)["ticket"].(string))), http.StatusUnauthorized)

	assertModelconfigMetadataOnly(t, wire, "fixture-key", bridgePassword, conversationToken)
	wire.assertGolden("modelconfig_shared_catalog_m4_contract.json")
}
