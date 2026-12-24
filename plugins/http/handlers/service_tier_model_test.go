package handlers_test

import (
	"encoding/json"
	"net/http"
	"slices"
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

func TestConversationTierOnlyEndpointPreservesModelAndReasoning(t *testing.T) {
	hn := newHarness(t)
	hn.h.Conversation = sessionapp.Open(sessiontest.Stores(hn.db, repositories.New(hn.db, nil, nil)), nil, hn.h.Agents, nil)
	configuration := modelconfigtest.Configuration{ID: "fast-codex", Name: "Fast model", Backend: "codex", State: "active", Binding: modelrouting.Binding{Kind: "platform", ModelID: "gpt-6.2-sol", AuxiliaryModelIDs: []string{"custom"}}}
	if err := hn.db.Create(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.h.Agents.Save(agentapi.Agent{Name: "Conversation", AcpBackend: "codex", ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: configuration.ID}}); err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: "conversation-fast", UserID: "admin", AgentName: "Conversation", Status: sessionstate.Running, CurrentConfigurationID: configuration.ID, CurrentReasoningEffort: "high"}
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body   map[string]any
		tier   string
		effort string
	}{
		{map[string]any{"serviceTier": "fast"}, "fast", "high"},
		{map[string]any{"reasoningEffort": "ultra"}, "fast", "ultra"},
		{map[string]any{"serviceTier": ""}, "", "ultra"},
	} {
		response := hn.do(http.MethodPost, "/api/conversations/conversation-fast/model", tc.body)
		if response.Code != http.StatusOK {
			t.Fatalf("settings %v: %d %s", tc.body, response.Code, response.Body)
		}
		var view sessionapp.ConversationView
		if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		if view.CurrentModelID != "" || view.CurrentServiceTier != tc.tier || !slices.Equal(view.ServiceTiers, []string{"fast"}) || view.CurrentReasoningEffort != tc.effort {
			t.Fatalf("settings changed an independent value: %+v", view)
		}
	}
	for _, body := range []map[string]any{
		{"modelId": "custom", "reasoningEffort": "", "serviceTier": "fast"},
		{"serviceTier": "turbo"},
	} {
		response := hn.do(http.MethodPost, "/api/conversations/conversation-fast/model", body)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("unsupported tier %v: %d %s", body, response.Code, response.Body)
		}
		var failure map[string]string
		if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || failure["code"] != "service_tier_unavailable" {
			t.Fatalf("error code: %+v %v", failure, err)
		}
	}
}
