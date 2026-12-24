package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/http/handlers/internal/ports"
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
	h.writePreviewModelCatalog(c, agent)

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

type previewCatalogSession struct {
	ports.Conversation
}

func (previewCatalogSession) SessionRecord(string, string) (conversationapi.SessionRecord, error) {
	return conversationapi.SessionRecord{AgentName: "writer"}, nil
}

type unavailableProfiles struct {
	agentapi.Profiles
	cause error
}

func (p unavailableProfiles) Lookup(string) (agentapi.Agent, bool, error) {
	return agentapi.Agent{}, false, p.cause
}

func TestPreviewModelCatalogKeepsLookupCausePrivate(t *testing.T) {
	cause := errors.New("internal snapshot read failed")
	h := &Handlers{Conversation: previewCatalogSession{}, Agents: unavailableProfiles{cause: cause}}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/model-catalog", nil)
	h.ConversationEmbedModelCatalog(c)

	var body struct{ Code string }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusServiceUnavailable || body.Code != string(agentcodes.ModelCatalogUnavailable) || strings.Contains(w.Body.String(), cause.Error()) {
		t.Fatalf("unexpected public response: %d %s", w.Code, w.Body.String())
	}
	if len(c.Errors) != 1 || !errors.Is(c.Errors.Last().Err, cause) {
		t.Fatalf("request diagnostic lost lookup cause: %v", c.Errors)
	}
}
