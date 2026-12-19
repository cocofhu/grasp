package session

import (
	"testing"

	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSessionOpenCodeVariantRemainsPinnedToItsModel(t *testing.T) {
	svc, _, _, db := newConversationFixture(t, 0, 3)
	const model = "opencode/gpt-5.5"
	cfg := modelconfigtest.Configuration{ID: "sandbox-fixture", State: "active", Backend: "opencode",
		Binding: modelrouting.Binding{Kind: "platform", CredentialID: "zen", ModelID: model,
			ToolSettings: modelrouting.ToolSettings{ModelEfforts: map[string]string{model: "turbo"}}}}
	if err := db.Save(&cfg).Error; err != nil {
		t.Fatal(err)
	}
	agent, _ := svc.agents.Get("agentA")
	agent.AcpBackend = cfg.Backend
	if err := conversationFixtureAgentCatalog(svc).Save(agent); err != nil {
		t.Fatal(err)
	}
	row := models.Conversation{ID: "custom-effort", UserID: "alice", AgentName: agent.Name, Status: models.ConversationStatusRunning, CurrentConfigurationID: cfg.ID, AppliedConfigurationID: cfg.ID}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetCurrentModelSettings(t.Context(), row.ID, row.UserID, nil, new("high"), nil); err == nil {
		t.Fatal("session overrode a custom model variant")
	}
	view, err := svc.SetCurrentModelSettings(t.Context(), row.ID, row.UserID, nil, new(""), nil)
	if err != nil || view.CurrentReasoningEffort != "turbo" || len(view.ReasoningEfforts) != 0 {
		t.Fatalf("clearing the setting dropped the pinned variant: %+v %v", view, err)
	}
	if got, locked := svc.lockedEffort(agent, "outside"); locked || got != "" || svc.reasoningEfforts(agent, "outside") != nil {
		t.Fatal("pinned level leaked to an unconfigured model")
	}
	cfg.Binding.ToolSettings.ModelEfforts[model] = "high"
	if err := db.Save(&cfg).Error; err != nil {
		t.Fatal(err)
	}
	if _, locked := svc.lockedEffort(agent, model); locked {
		t.Fatal("standard choice locked the session")
	}
	cfg.Binding.ToolSettings.ModelEfforts[model] = "invalid variant"
	if err := db.Save(&cfg).Error; err != nil {
		t.Fatal(err)
	}
	if got := svc.configuredOpenCodeEffort(agent, model); got != "" {
		t.Fatalf("accepted invalid effort %q", got)
	}
}

func TestLiveEffortRejectsStaleProviderAndModelBindings(t *testing.T) {
	svc, _, _, db := newConversationFixture(t, 0, 3)
	cfg := modelconfigtest.Configuration{ID: "sandbox-fixture", State: "active", Backend: "deepseek_harness",
		Binding: modelrouting.Binding{Kind: "connection", ConnectionID: "rotated", ModelID: "kimi"}}
	agent, _ := svc.agents.Get("agentA")
	agent.AcpBackend = cfg.Backend
	row := &conversationapi.Session{ID: "stale", AgentName: agent.Name, SandboxID: 9, Status: models.ConversationStatusRunning, CurrentConfigurationID: cfg.ID, AppliedConfigurationID: cfg.ID}
	assertUnavailable := func(model string) {
		t.Helper()
		if choices := svc.liveReasoningEfforts(t.Context(), row, agent, model); choices != nil {
			t.Fatalf("unavailable model %q returned live choices %v", model, choices)
		}
		if svc.validateSessionReasoningEffort(t.Context(), row, agent, model, "custom") == nil {
			t.Fatal("invalid model selection accepted an effort")
		}
	}
	assertUnavailable("")
	if err := db.Save(&cfg).Error; err != nil {
		t.Fatal(err)
	}
	assertUnavailable("outside")
	assertUnavailable("kimi")
	account := modelconfigtest.Connection{ID: cfg.Binding.ConnectionID, State: "active", Models: []modelrouting.Model{{ID: "other"}}}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	assertUnavailable("kimi")
	account.Models[0].ID = "kimi"
	if err := db.Save(&account).Error; err != nil {
		t.Fatal(err)
	}
	assertUnavailable("kimi")
}

func TestSessionEffortChangeRequiresAnAvailableAgent(t *testing.T) {
	svc, _, _, db := newConversationFixture(t, 0, 3)
	for _, row := range []models.Conversation{
		{ID: "unavailable", AgentName: "agentA", UserID: "alice", Status: models.ConversationStatusError},
		{ID: "missing", AgentName: "gone", UserID: "alice", Status: models.ConversationStatusRunning},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SetCurrentModelSettings(t.Context(), row.ID, row.UserID, nil, new("high"), nil); err == nil {
			t.Fatalf("%s session changed effort", row.ID)
		}
		saved, err := svc.Require(row.ID, row.UserID)
		if err != nil || saved.CurrentReasoningEffort != "" {
			t.Fatalf("rejected selection was written: %v", err)
		}
	}
}
