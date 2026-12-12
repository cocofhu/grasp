package engine

import (
	"testing"

	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
)

func TestTierOnlyLaunchUsesPrimaryAndCarriesSpeedToVisit(t *testing.T) {
	graph := launchModelGraph()
	eng, db := setupEngineGraph(t, graph)
	seedLaunchModels(t, db)
	if err := db.Save(&modelconfigtest.Configuration{ID: "group", Backend: "codex", State: "active", Binding: modelrouting.Binding{Kind: "platform", CredentialID: "login", ModelID: "gpt-6.2-sol"}}).Error; err != nil {
		t.Fatal(err)
	}
	eng.SetAgents(launchAgents())
	if _, err := eng.normalizeLaunchModel(&graph, LaunchChoice{Set: true, ServiceTier: "turbo"}); err == nil {
		t.Fatal("an undeclared launch tier was accepted")
	}
	choice, err := eng.normalizeLaunchModel(&graph, LaunchChoice{Set: true, ServiceTier: "fast"})
	if err != nil || choice.ServiceTier != "fast" || choice.ModelID != "" || choice.ConfigurationID != "group" || choice.ReasoningEffort != "" {
		t.Fatalf("tier-only launch changed model or effort: %+v %v", choice, err)
	}
	run, err := eng.StartRunWithFirstMessage("wf", nil, "manual", "", nil, nil, "", nil, choice)
	if err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, run.ID, string(models.RunStatusWaitingHuman))
	f := eng.Sessions.(*sessionExecutionFixture)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.opens) != 1 || f.opens[0].ServiceTier != "fast" || f.opens[0].ModelID != "" || f.opens[0].ReasoningEffort != "" {
		t.Fatalf("opening session lost independent speed selection: %+v", f.opens)
	}
}
