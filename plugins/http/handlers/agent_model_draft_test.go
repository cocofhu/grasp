package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	cataloghttp "github.com/cocofhu/grasp/plugins/agent/catalog/httpapi"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

func TestUnconfiguredAgentDraftDoesNotDeriveModelBinding(t *testing.T) {
	validated := false
	agents := agentcatalogtest.NewWithOptions(t.TempDir(), agentcatalogtest.Options{
		ValidateModelBinding: func(_ string, binding *modelrouting.AgentBinding) error {
			validated = true
			return modelrouting.ValidateConfigurationReference(binding)
		},
	})
	if err := agents.Save(agentapi.Agent{Name: "draft", AcpBackend: "cursor", Env: map[string]string{"PROJECT": "demo"}}); err != nil {
		t.Fatal(err)
	}
	h := &handlers.Handlers{}
	catalog := cataloghttp.Handlers{Catalog: agents, Transport: h.CatalogTransport()}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/agents/:name", catalog.GetAgent)
	router.PUT("/agents/:name", catalog.SaveAgent)
	call := func(method string, body []byte) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/agents/draft", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, req)
		return response
	}
	response := call("GET", nil)
	if response.Code != 200 || bytes.Contains(response.Body.Bytes(), []byte(`"modelBinding"`)) {
		t.Fatalf("draft read: %d %s", response.Code, response.Body)
	}
	var draft agentapi.Agent
	if err := json.Unmarshal(response.Body.Bytes(), &draft); err != nil {
		t.Fatal(err)
	}
	draft.Files = []agentapi.AgentFile{{Path: "notes.md", Content: "Draft work"}}
	body, _ := json.Marshal(draft)
	if response = call("PUT", body); response.Code != 200 {
		t.Fatalf("save draft: %d %s", response.Code, response.Body)
	}
	if validated {
		t.Fatal("draft invoked model resolver")
	}
	saved, _ := agents.Get("draft")
	if saved.ModelBinding != nil {
		t.Fatal("draft acquired an implicit model binding")
	}
	body = []byte(`{"acpBackend":"cursor","modelBinding":{"kind":"platform","credentialId":"old-key"}}`)
	if response = call("PUT", body); response.Code != 400 {
		t.Fatalf("direct binding accepted: %d %s", response.Code, response.Body)
	}
}
