package handlers_test

import (
	"net/http"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestM4ConversationLifecycleHTTPContract(t *testing.T) {
	hn := newHarness(t)

	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)
	stamp := time.Date(2025, time.January, 3, 1, 2, 3, 0, time.UTC)
	config := modelconfigtest.Configuration{
		ID: "m4-conversation-model-config", Name: "M4 Conversation model", Backend: "codex", State: "active",
		Binding: modelrouting.Binding{Kind: "platform", ModelID: "gpt-6.1-sol", AuxiliaryModelIDs: []string{"gpt-6-astra"}},
	}
	seedM4HTTPRows(t, hn, &config)
	if err := hn.agents.Save(agentapi.Agent{
		Name: "M4Conversation", AcpBackend: "codex", ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: config.ID},
	}); err != nil {
		t.Fatal(err)
	}
	project := "project-with-model"
	sandbox := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("m4-conversation-lifecycle"), ProjectID: project, ProjectOwner: "admin",
		Status: sandboxstate.SandboxStatusRunning, CreatedAt: stamp, UpdatedAt: stamp,
	}
	seedM4HTTPRows(t, hn, &sandbox)
	hn.fg.Seed(sandbox.Name)
	session := conversationschema.Conversation{
		ID: "with-model", ProjectID: project, SpaceID: "root", ChatID: "fixture-chat", UserID: "admin", Title: "Retain next-session choice", AgentName: "M4Conversation",
		SandboxID: sandbox.ID, Status: sessionstate.Running, CreatedAt: stamp, UpdatedAt: stamp,
		CurrentModelID: "gpt-6-astra", CurrentReasoningEffort: "high",
		AppliedConfigurationID: config.ID, AppliedModelID: "gpt-6-astra", AppliedReasoningEffort: "high",
	}
	seedM4HTTPRows(t, hn,
		&session,
		&conversationschema.Conversation{ID: "closed", UserID: "admin", AgentName: "Missing", Status: sessionstate.Closed, CreatedAt: stamp, UpdatedAt: stamp},
		&conversationschema.Conversation{ID: "no-resident", UserID: "admin", Status: sessionstate.Running, CreatedAt: stamp, UpdatedAt: stamp},
	)
	contract := newM4HTTPContract(t, hn)
	base := "/api/conversations/"
	contract.request("restart_active", http.MethodPost, base+"no-resident/restart", nil, http.StatusConflict)
	contract.request("restart_agent_missing", http.MethodPost, base+"closed/restart", nil, http.StatusBadRequest)
	load := func(id string) conversationschema.Conversation {
		t.Helper()
		var row conversationschema.Conversation
		if err := hn.db.First(&row, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	closeBefore := time.Now()
	closed := contract.request("close", http.MethodPost, base+"no-resident/close", nil, http.StatusOK)
	closeAfter := time.Now()
	saved := load("no-resident")
	if saved.ClosedAt == nil || saved.Status != sessionstate.Closed {
		t.Fatalf("session not closed: %v", saved.Status)
	}
	m4HTTPRequestTime(t, closed, "closedAt", *saved.ClosedAt, closeBefore, closeAfter)
	m4HTTPRequestTime(t, closed, "updatedAt", saved.UpdatedAt, closeBefore, closeAfter)
	m4HTTPRequestTime(t, closed, "lastActiveAt", *saved.LastActiveAt, closeBefore, closeAfter)
	closedAgain := contract.request("close_idempotent", http.MethodPost, base+"no-resident/close", nil, http.StatusOK)
	m4HTTPRequestTime(t, closedAgain, "closedAt", *saved.ClosedAt, closeBefore, closeAfter)
	m4HTTPRequestTime(t, closedAgain, "updatedAt", saved.UpdatedAt, closeBefore, closeAfter)
	m4HTTPRequestTime(t, closedAgain, "lastActiveAt", *saved.LastActiveAt, closeBefore, closeAfter)

	model := base + session.ID + "/model"
	embed := "/embed-api/conversations/" + session.ID + "/model"
	contract.request("model_malformed", http.MethodPost, model, "bad body", http.StatusBadRequest)
	var valid map[string]string
	anonymous := hn.doEmbed(http.MethodPost, embed, map[string]any{}, nil)
	if embedSelected() {
		valid = m4ConversationQueueBearer(t, hn, session.ID, session.UserID)
		contract.record("embed_model_anonymous", anonymous, http.StatusUnauthorized)
		contract.record("embed_model_invalid_effort", hn.doEmbed(http.MethodPost, embed, map[string]any{"reasoningEffort": "invalid"}, valid), http.StatusBadRequest)
	} else {
		assertEmbedRouteAbsent(t, anonymous, embed)
	}
	before := time.Now()
	toUltra := contract.request("model_effort", http.MethodPost, model, map[string]any{"reasoningEffort": "ultra"}, http.StatusOK)
	after := time.Now()
	current := load(session.ID)
	if current.CurrentModelID != "gpt-6-astra" || current.CurrentReasoningEffort != "ultra" || current.AppliedReasoningEffort != "high" {
		t.Fatalf("unexpected effort update: %q %q %q", current.CurrentModelID, current.CurrentReasoningEffort, current.AppliedReasoningEffort)
	}
	m4HTTPRequestTime(t, toUltra, "updatedAt", current.UpdatedAt, before, after)
	before = time.Now()
	primary := map[string]any{"modelId": "", "reasoningEffort": ""}
	var toPrimary any
	if embedSelected() {
		toPrimary = contract.record("embed_model_explicit_primary", hn.doEmbed(http.MethodPost, embed, primary, valid), http.StatusOK)
	} else {
		toPrimary = shareContractJSON(t, hn.do(http.MethodPost, model, primary), http.StatusOK)
	}
	after = time.Now()
	current = load(session.ID)
	if current.CurrentModelID != "" || current.CurrentReasoningEffort != "" || current.AppliedModelID != "gpt-6-astra" {
		t.Fatalf("unexpected explicit primary: %q %q %q", current.CurrentModelID, current.CurrentReasoningEffort, current.AppliedModelID)
	}
	m4HTTPRequestTime(t, toPrimary, "updatedAt", current.UpdatedAt, before, after)
	contract.assertConversationGolden("conversation_m4_lifecycle_contract.json")
}
