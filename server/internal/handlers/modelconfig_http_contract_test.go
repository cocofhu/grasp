package handlers_test

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/lifecycle/lifecycletest"

	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	preview "github.com/cocofhu/grasp/internal/preview"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/opencodecatalog"
	"github.com/cocofhu/grasp/internal/router"
	"gorm.io/gorm"
)

const (
	modelConnectionPath    = "/api/workspace/model-connections"
	modelConfigurationPath = "/api/workspace/model-configurations"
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
	hn.h.ModelConnections = modelconfig.NewConnections(hn.db)
	hn.h.ModelConfigurations = modelconfig.NewConfigurations(hn.db)
	hn.r = router.New(hn.h, config.GetConfig)
	return hn
}

func TestM4ModelconfigWorkspaceHTTPContract(t *testing.T) {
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
	wire.request("discovery_fallback", http.MethodGet, connectionPath+"/models", nil, http.StatusOK)
	if after, err := hn.h.ModelConnections.Get(connectionID); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("discovery changed the saved connection: %+v, %v", after, err)
	}
	wire.request("discovery_missing", http.MethodGet, modelConnectionPath+"/missing/models", nil, http.StatusNotFound)
	wire.request("connection_list", http.MethodGet, modelConnectionPath, nil, http.StatusOK)

	wire.request("configuration_empty", http.MethodGet, modelConfigurationPath, nil, http.StatusOK)
	configuration := modelrouting.Configuration{Name: " Cursor default ", Backend: modelrouting.BackendCursor,
		Binding: modelrouting.Binding{Kind: modelrouting.BindingPlatform, CredentialID: toolKey.ID, ModelID: "auto"}}
	saved := wire.request("configuration_create", http.MethodPost, modelConfigurationPath, configuration, http.StatusCreated).(map[string]any)
	configurationID := modelconfigID(t, saved, "model-")
	configurationPath := modelConfigurationPath + "/" + configurationID
	wire.request("configuration_get", http.MethodGet, configurationPath, nil, http.StatusOK)
	configuration.Name = "Cursor edited"
	wire.request("configuration_put", http.MethodPut, configurationPath, configuration, http.StatusOK)
	configuration.Backend = modelrouting.BackendTrae
	wire.request("configuration_tool_immutable", http.MethodPut, configurationPath, configuration, http.StatusBadRequest)
	configuration.Backend = modelrouting.BackendCursor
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
	wire.assertGolden("modelconfig_workspace_m4_contract.json")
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
	wire.request("capabilities", http.MethodGet, "/api/workspace/tool-capabilities", nil, http.StatusOK)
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
	wire.request("providers_fallback", http.MethodGet, providers, nil, http.StatusOK)
	wire.request("provider_fallback", http.MethodGet, providers+"/opencode/models", nil, http.StatusOK)
	wire.request("cli_fallback", http.MethodGet, backend+"opencode/models", nil, http.StatusOK)
	wire.assertGolden("modelconfig_catalog_m4_contract.json")
}

func TestM4ModelconfigSharedCatalogHTTPContract(t *testing.T) {
	hn := newModelconfigHTTPHarness(t)
	wire := newM4HTTPContract(t, hn)
	const runID, nodeID = "model-catalog-run", "clarify"
	seedVisitWireRun(t, hn, runID, nodeID)
	seedDirectPreview(t, hn, runID, nodeID)
	visitToken := redeem(t, hn, issueSessionTicket(t, hn, runID, nodeID))["token"].(string)
	visitPath := "/embed-api/runs/" + runID + "/nodes/" + nodeID + "/model-catalog"
	wire.record("visit_owner", hn.doEmbed(http.MethodGet, visitPath, nil, bearerHeader(visitToken)), http.StatusOK)
	wire.record("visit_cross_node", hn.doEmbed(http.MethodGet, "/embed-api/runs/"+runID+"/nodes/no-agent/model-catalog", nil, bearerHeader(visitToken)), http.StatusUnauthorized)
	wire.record("visit_no_token", hn.doEmbed(http.MethodGet, visitPath, nil, nil), http.StatusUnauthorized)

	const soloRun, soloID = "model-catalog-solo-run", "model-catalog-solo"
	if err := hn.h.Agents.Save(agentapi.Agent{Name: visitWireAgent, AcpBackend: modelrouting.BackendCodex,
		Capabilities: testPreviewCaps, ModelBinding: modelrouting.ConfigurationReference(visitWireGroup),
	}); err != nil {
		t.Fatal(err)
	}
	var bridgeFail atomic.Bool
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
		if bridgeFail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"configured":true,"default":"fixture-primary","models":[{"id":"fixture-primary","name":"Fixture model","reasoningEfforts":["high"],"serviceTiers":["fast"]}]}`))
	}))
	t.Cleanup(bridge.Close)
	address := bridge.Listener.Addr().(*net.TCPAddr)
	sandbox := models.Sandbox{Name: "catalog-solo-sandbox", RunID: soloRun, ThreadID: soloID,
		Profile: visitWireAgent, Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning,
		Host: address.IP.String(), ACPPort: address.Port, Token: bridgePassword}
	seedM4HTTPRows(t, hn, &sandbox)
	seedM4HTTPRows(t, hn, &models.SoloSession{ID: soloID, UserID: "admin", AgentName: sandbox.Profile,
		SandboxID: sandbox.ID, Status: models.SoloStatusRunning})
	hn.h.Solo = solosession.NewSoloService(hn.db, nil, hn.h.Agents, nil)
	preview := hn.h.Preview.(*preview.Service)
	preview.SetAgentsForTest(hn.h.Agents)
	if err := preview.ReplacePreview(mcp.PreviewPort{
		RunID: soloRun, NodeID: "solo", Port: 18080, SandboxName: sandbox.Name, Host: strings.TrimRight(embedDirectURL, "/"),
		Healthy: true, Mode: mcp.PreviewModeDirect, DirectURL: embedDirectURL,
	}); err != nil {
		t.Fatal(err)
	}
	issued := hn.do(http.MethodPost, "/api/solo/sessions/"+soloID+"/embed-ticket", nil)
	if issued.Code != http.StatusOK {
		t.Fatalf("issue Solo embed token: %d %s", issued.Code, issued.Body)
	}
	soloToken := redeem(t, hn, parseJSON(t, issued)["ticket"].(string))["token"].(string)
	soloPath := "/embed-api/solo/" + soloRun + "/model-catalog"
	wire.record("solo_owner", hn.doEmbed(http.MethodGet, soloPath, nil, bearerHeader(soloToken)), http.StatusOK)
	wire.record("solo_wrong_token_kind", hn.doEmbed(http.MethodGet, soloPath, nil, bearerHeader(visitToken)), http.StatusUnauthorized)

	const publicCatalog = "/public/approvals/app/model-catalog"
	requestHeaders := map[string]string{headerShareRequest: "1", "Origin": "http://" + publicHost, headerShareToken: "invalid"}
	wire.record("public_invalid_link", hn.doEmbed(http.MethodGet, publicCatalog, nil, requestHeaders), http.StatusGone)
	sharePath := "/api/solo/sessions/" + soloID + "/preview-share"
	for _, mode := range []string{models.PreviewChatMain, models.PreviewChatIsolated} {
		body := map[string]any{"port": 18080, "chatMode": mode}
		link := hn.do(http.MethodPost, sharePath, body)
		if link.Code != http.StatusOK {
			t.Fatalf("create %s link: %d %s", mode, link.Code, link.Body)
		}
		_, token, found := strings.Cut(parseJSON(t, link)["url"].(string), "/public/approvals/app#t=")
		if !found || token == "" {
			t.Fatalf("share link has no fragment token: %s", link.Body)
		}
		requestHeaders[headerShareToken] = token
		wire.record("public_"+mode, hn.doEmbed(http.MethodGet, publicCatalog, nil, requestHeaders), http.StatusOK)
		if mode == models.PreviewChatIsolated {
			bridgeFail.Store(true)
			wire.record("public_isolated_bridge_unavailable", hn.doEmbed(http.MethodGet, publicCatalog, nil, requestHeaders), http.StatusServiceUnavailable)
		}
		removed := hn.do(http.MethodDelete, sharePath, body)
		if removed.Code != http.StatusOK {
			t.Fatalf("revoke %s link: %d %s", mode, removed.Code, removed.Body)
		}
		wire.record("public_revoked_"+mode, hn.doEmbed(http.MethodGet, publicCatalog, nil, requestHeaders), http.StatusGone)
	}
	assertModelconfigMetadataOnly(t, wire, "fixture-key", bridgePassword, visitToken, soloToken)
	wire.assertGolden("modelconfig_shared_catalog_m4_contract.json")
}
