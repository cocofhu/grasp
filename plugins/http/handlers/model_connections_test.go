package handlers_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	modelconfighttp "github.com/cocofhu/grasp/plugins/agent/modelconfig/httpapi"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/http/router"
)

func TestModelConnectionHandlerLifecycle(t *testing.T) {
	t.Setenv(crypto.SecretsKeyEnv, base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "connections.db"))
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	key, err := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential).Create(credentialapi.CredentialInput{Purpose: "model_api", Issuer: "deepseek", Name: "Key", Value: "secret-handler-value"})
	if err != nil {
		t.Fatal(err)
	}
	h := &handlers.Handlers{ModelConnections: modelcatalog.NewConnections(db)}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	modelconfighttp.Register(router.Group("/api"), h.ModelConfigRouteConfig())
	request := func(method, path, body string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, req)
		if strings.Contains(response.Body.String(), "secret-handler-value") {
			t.Fatal("handler leaked secret")
		}
		return response
	}
	response := request("GET", modelConnectionPath, "")
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"items":[]`) {
		t.Fatalf("empty list: %d %s", response.Code, response.Body)
	}
	body := `{"name":"Service","providerId":"deepseek","protocol":"openai-chat-completions","baseUrl":"https://example.com/v1","credentialId":"` + key.ID + `","models":[{"id":"vendor/model"}]}`
	response = request("POST", modelConnectionPath, body)
	if response.Code != 201 {
		t.Fatalf("create: %d %s", response.Code, response.Body)
	}
	var connection modelrouting.Connection
	if err := json.Unmarshal(response.Body.Bytes(), &connection); err != nil {
		t.Fatal(err)
	}
	if response = request("GET", modelConnectionPath+"/"+connection.ID, ""); response.Code != 200 {
		t.Fatal(response.Body)
	}
	response = request("PUT", modelConnectionPath+"/"+connection.ID, body)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"revision":2`) {
		t.Fatalf("update: %d %s", response.Code, response.Body)
	}
	if response = request("GET", "/api/installation/tool-capabilities", ""); response.Code != 200 || !strings.Contains(response.Body.String(), `"verification":"not-run"`) {
		t.Fatal(response.Body)
	}
	for _, method := range []string{"POST", "PUT"} {
		path := modelConnectionPath
		if method == "PUT" {
			path += "/" + connection.ID
		}
		if response = request(method, path, `{"credentialId":"secret-handler-value"`); response.Code != 400 {
			t.Fatal(response.Body)
		}
	}
	if response = request("POST", modelConnectionPath, `{"name":"Bad"}`); response.Code != 400 {
		t.Fatal(response.Body)
	}
	if response = request("PUT", modelConnectionPath+"/missing", body); response.Code != 404 {
		t.Fatal(response.Body)
	}
	if response = request("DELETE", modelConnectionPath+"/"+connection.ID, ""); response.Code != 200 {
		t.Fatal(response.Body)
	}
	for _, method := range []string{"GET", "DELETE"} {
		if response = request(method, modelConnectionPath+"/"+connection.ID, ""); response.Code != 404 {
			t.Fatal(response.Body)
		}
	}
}

func TestModelConnectionDiscoveryMetadataAndSafeRetryError(t *testing.T) {
	t.Setenv(crypto.SecretsKeyEnv, base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	hn := newHarness(t)
	enableAdmin(t, hn.db)
	hn.cookie = hn.login(t)
	service := modelcatalog.NewConnections(hn.db)
	// Build the normal authenticated routes with their real model service.
	hn.h.ModelConnections = service
	hn.r = router.New(hn.h, config.GetConfig)
	key, err := lifecycletest.NewCredentialService(hn.db, modelconfig.DeleteConnectionsForCredential).Create(credentialapi.CredentialInput{Purpose: "model_api", Issuer: "custom", Name: "Discovery", Value: "discovery-private-key"})
	if err != nil {
		t.Fatal(err)
	}
	var fail atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"discovery-private-key"}`))
			return
		}
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer discovery-private-key" {
			t.Error("discovery did not use the selected saved account")
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"provider/raw-model","name":"Provider model"}]}`))
	}))
	t.Cleanup(upstream.Close)
	connection, err := service.Create(modelrouting.Connection{Name: "Catalog", ProviderID: "custom", Protocol: modelrouting.ProtocolChat, BaseURL: upstream.URL + "/v1", CredentialID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/installation/model-connections/" + connection.ID + "/models"
	response := hn.do(http.MethodGet, path, nil)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"source":"discovered"`) || !strings.Contains(response.Body.String(), `"id":"provider/raw-model"`) || strings.Contains(response.Body.String(), "discovery-private-key") {
		t.Fatalf("discovery API: %d %s", response.Code, response.Body.String())
	}
	fail.Store(true)
	response = hn.do(http.MethodGet, path, nil)
	if response.Code != http.StatusBadGateway || strings.Contains(response.Body.String(), `"models":`) || !strings.Contains(response.Body.String(), `"code":"model_discovery_failed"`) || !strings.Contains(response.Body.String(), `"message":`) || strings.Contains(response.Body.String(), `"error":`) || strings.Contains(response.Body.String(), "discovery-private-key") {
		t.Fatalf("unsafe discovery failure: %d %s", response.Code, response.Body.String())
	}
	if response = hn.do(http.MethodGet, "/api/installation/model-connections/missing/models", nil); response.Code != http.StatusNotFound {
		t.Fatalf("missing connection discovery: %d", response.Code)
	}
	hn.cookie = ""
	if response = hn.do(http.MethodGet, path, nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("discovery skipped workspace authentication: %d", response.Code)
	}
}
