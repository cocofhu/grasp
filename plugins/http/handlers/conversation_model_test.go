package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"

	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
)

func TestConversationModelEndpointPreservesOmittedModelForEffortOnly(t *testing.T) {
	hn := newHarness(t)
	hn.h.Conversation = sessionapp.Open(sessiontest.Stores(hn.db, repositories.New(hn.db, nil, nil)), nil, hn.h.Agents, nil)
	configuration := modelconfigtest.Configuration{ID: "conversation-codex", Name: "Conversation model", Backend: "codex", State: "active", Binding: modelrouting.Binding{Kind: "platform", ModelID: "gpt-6.1-sol", AuxiliaryModelIDs: []string{"gpt-6-astra"}}}
	if err := hn.db.Create(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.h.Agents.Save(agentapi.Agent{Name: "Conversation", AcpBackend: "codex", ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: configuration.ID}}); err != nil {
		t.Fatal(err)
	}
	row := &conversationschema.Conversation{ID: "conversation-effort", UserID: "admin", AgentName: "Conversation", Status: sessionstate.Running, CurrentModelID: "gpt-6-astra", CurrentReasoningEffort: "high"}
	if err := hn.db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	response := hn.do(http.MethodPost, "/api/conversations/conversation-effort/model", map[string]string{"reasoningEffort": "ultra"})
	if response.Code != http.StatusOK {
		t.Fatalf("effort-only: %d %s", response.Code, response.Body)
	}
	var view sessionapp.ConversationView
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.CurrentModelID != "gpt-6-astra" || view.CurrentReasoningEffort != "ultra" || len(view.ReasoningEfforts) == 0 {
		t.Fatalf("effort-only changed model or lost options: %+v", view)
	}
	response = hn.do(http.MethodPost, "/api/conversations/conversation-effort/model", map[string]string{"reasoningEffort": "invented"})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("unsupported effort: %d %s", response.Code, response.Body)
	}
	var failure map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	if failure["code"] != "reasoning_effort_unavailable" {
		t.Fatalf("error code: %+v", failure)
	}
	response = hn.do(http.MethodPost, "/api/conversations/conversation-effort/model", map[string]string{"reasoningEffort": ""})
	if response.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", response.Code, response.Body)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.CurrentModelID != "gpt-6-astra" || view.CurrentReasoningEffort != "" {
		t.Fatalf("reset changed model: %+v", view)
	}
}
