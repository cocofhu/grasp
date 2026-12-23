package session

import (
	"context"
	"errors"
	"slices"
	"testing"

	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	agentlifecycle "github.com/cocofhu/grasp/plugins/agent/lifecycle"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
)

func serviceTierFixture(t *testing.T) *Service {
	t.Helper()
	base, _, _, db := newConversationFixture(t, 0, 3)
	configuration := modelconfigtest.Configuration{ID: "sandbox-fixture", Backend: "codex", State: "active", Binding: modelrouting.Binding{
		Kind: "platform", CredentialID: "key", ModelID: "gpt-6.2-sol", AuxiliaryModelIDs: []string{"gpt-6.2-astra", "custom"},
	}}
	if err := db.Save(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	conversationFixtureAgentCatalog(base).SetModelConfigurationResolver(func(*modelrouting.AgentBinding) (string, error) { return "codex", nil })
	agent, _ := base.agents.Get("agentA")
	agent.AcpBackend = "codex"
	if err := conversationFixtureAgentCatalog(base).Save(agent); err != nil {
		t.Fatal(err)
	}
	return New(db, nil, base.agents, repositories.New(db, nil, nil))
}

func TestServiceTierPreservesEffortAndAppliesOnlyAtNextTurn(t *testing.T) {
	conversation := serviceTierFixture(t)
	row := conversationschema.Conversation{ID: "fast-settings", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running,
		CurrentConfigurationID: "sandbox-fixture", AppliedConfigurationID: "sandbox-fixture",
		CurrentReasoningEffort: "high", AppliedReasoningEffort: "high"}
	if err := conversation.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	viewer, stop, err := conversation.Subscribe(row.ID, "alice", -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	<-viewer
	fast := "fast"
	view, err := conversation.SetCurrentModelRouteSettings(context.Background(), row.ID, "alice", nil, nil, nil, &fast)
	if err != nil || view.CurrentServiceTier != "fast" || !slices.Equal(view.ServiceTiers, []string{"fast"}) || view.AppliedServiceTier != "" || view.CurrentReasoningEffort != "high" || view.CurrentModelID != "" {
		t.Fatalf("tier-only selection changed another setting or applied early: %+v %v", view, err)
	}
	event := <-viewer
	if event.Event != string(ConversationEventModel) || event.Payload["serviceTier"] != "fast" || !slices.Equal(event.Payload["serviceTiers"].([]string), []string{"fast"}) || event.Payload["pendingChange"] != "serviceTier" {
		t.Fatalf("tier change notification incomplete: %+v", event)
	}
	view, err = conversation.SetCurrentModelRouteSettings(context.Background(), row.ID, "alice", nil, new("gpt-6.2-astra"), new("medium"), nil)
	if err != nil || view.CurrentServiceTier != "fast" || view.CurrentReasoningEffort != "medium" {
		t.Fatalf("compatible model/effort change lost its tier: %+v %v", view, err)
	}
	view, err = conversation.SetCurrentModelRouteSettings(context.Background(), row.ID, "alice", nil, new("custom"), nil, nil)
	if err != nil || view.CurrentServiceTier != "" || len(view.ServiceTiers) != 0 || view.ServiceTiers == nil {
		t.Fatalf("unsupported model inherited the tier: %+v %v", view, err)
	}
	_, err = conversation.SetCurrentModelRouteSettings(context.Background(), row.ID, "alice", nil, nil, nil, &fast)
	var inputErr *ConversationError
	if !errors.As(err, &inputErr) || inputErr.Code != "service_tier_unavailable" {
		t.Fatalf("unsupported tier accepted: %v", err)
	}
	stored, _ := conversation.Require(row.ID, "alice")
	if stored.CurrentModelID != "custom" || stored.CurrentServiceTier != "" {
		t.Fatalf("rejected tier wrote the selection: %+v", stored)
	}
}

func TestServiceTierFollowsTheResponsesConnection(t *testing.T) {
	credentialtest.SetKey(t)
	conversation := serviceTierFixture(t)
	removal := agentlifecycle.NewCredentialRemoval(conversation.db, credential.NewRemoval(conversation.db), modelconfig.DeleteConnectionsForCredential)
	key, err := credential.New(conversation.db, removal.RemoveCredential).Create(credentialapi.CredentialInput{
		Purpose: "model_api", Issuer: "deepseek", Name: "API key", Value: "private-model-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	connections := modelcatalog.NewConnections(conversation.db)
	connection, err := connections.Create(modelrouting.Connection{
		Name: "OpenAI", ProviderID: "openai", Protocol: modelrouting.ProtocolResponses, BaseURL: "https://api.openai.com/v1", CredentialID: key.ID,
		Models:            []modelrouting.Model{{ID: "gpt-6.2-sol"}, {ID: "custom"}},
		ModelServiceTiers: map[string][]string{"custom": {"fast"}},
	})
	if err != nil || !slices.Equal(connection.ModelServiceTiers["gpt-6.2-sol"], []string{"fast"}) || len(connection.ModelServiceTiers) != 1 {
		t.Fatalf("official API capability = %v, err = %v", connection.ModelServiceTiers, err)
	}
	catalog, err := connections.List()
	if err != nil || len(catalog) != 1 || !slices.Equal(catalog[0].ModelServiceTiers["gpt-6.2-sol"], []string{"fast"}) {
		t.Fatalf("connection list did not advertise Fast: %+v, %v", catalog, err)
	}
	var configuration modelconfigtest.Configuration
	if err := conversation.db.First(&configuration, "id = ?", "sandbox-fixture").Error; err != nil {
		t.Fatal(err)
	}
	configuration.Binding = modelrouting.Binding{
		Kind: "connection", ConnectionID: connection.ID, ModelID: "gpt-6.2-sol", AuxiliaryModelIDs: []string{"custom"},
	}
	if err := conversation.db.Save(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: "api-fast-settings", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running,
		CurrentConfigurationID: configuration.ID, AppliedConfigurationID: configuration.ID,
		CurrentReasoningEffort: "high", AppliedReasoningEffort: "high"}
	if err := conversation.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	fast := "fast"
	view, err := conversation.SetCurrentModelRouteSettings(context.Background(), row.ID, "alice", nil, nil, nil, &fast)
	if err != nil || view.CurrentServiceTier != "fast" || !slices.Equal(view.ServiceTiers, []string{"fast"}) || view.AppliedServiceTier != "" || view.CurrentReasoningEffort != "high" {
		t.Fatalf("API Fast selection changed another setting or was rejected: %+v, %v", view, err)
	}
	connection.BaseURL = "https://compatible.example.test/v1"
	updated, err := connections.Update(connection.ID, connection)
	if err != nil || len(updated.ModelServiceTiers) != 0 {
		t.Fatalf("compatible route inherited Fast: %v, %v", updated.ModelServiceTiers, err)
	}
	_, err = conversation.SetCurrentModelRouteSettings(context.Background(), row.ID, "alice", nil, nil, nil, &fast)
	var inputErr *ConversationError
	if !errors.As(err, &inputErr) || inputErr.Code != "service_tier_unavailable" {
		t.Fatalf("compatible route accepted Fast: %v", err)
	}
}
