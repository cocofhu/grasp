package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
)

func TestPreviewModelCatalogKeysCodeBuddyListsBySite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/site.db")
	if err != nil {
		t.Fatal(err)
	}
	h := &Handlers{ModelConfigurations: modelcatalog.NewConfigurations(db), ModelConnections: lifecycletest.NewConnections(db)}
	groups := map[string]modelrouting.Binding{
		"ioa-group":        {Kind: "platform", CredentialID: "k", ModelID: "claude-sonnet-5", ToolSettings: modelrouting.ToolSettings{Site: "ioa"}},
		"unspecified-site": {Kind: "platform", CredentialID: "k", ModelID: "deepseek-v4.1-flash"},
	}
	for id, binding := range groups {
		if err := db.Create(&modelconfigtest.Configuration{ID: id, State: "active", Backend: clicatalog.BackendCodeBuddy, Binding: binding}).Error; err != nil {
			t.Fatal(err)
		}
	}
	agent := agentapi.Agent{Name: "site-agent", AcpBackend: clicatalog.BackendCodeBuddy, ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "ioa-group", ConfigurationIDs: []string{"ioa-group", "unspecified-site"}}}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/model-catalog", nil)
	h.writePreviewModelCatalog(c, agent, true)

	var body struct {
		Configurations []modelrouting.Configuration  `json:"configurations"`
		CliModels      map[string][]clicatalog.Model `json:"cliModels"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("%v: %s", err, w.Body.String())
	}
	if len(body.CliModels["codebuddy@ioa"]) == 0 || body.CliModels["codebuddy@ioa"][0].ID != "claude-sonnet-5" {
		t.Fatalf("iOA list missing: %v", body.CliModels)
	}
	if len(body.CliModels["codebuddy"]) == 0 || body.CliModels["codebuddy"][0].ID != "deepseek-v4.1-flash" {
		t.Fatalf("default list missing: %v", body.CliModels)
	}
	for _, configuration := range body.Configurations {
		want := groups[configuration.ID].ToolSettings.Site
		if configuration.Binding.ToolSettings.Site != want || configuration.Binding.CredentialID != "" {
			t.Fatalf("%s: site %q credential %q", configuration.ID, configuration.Binding.ToolSettings.Site, configuration.Binding.CredentialID)
		}
	}
}
