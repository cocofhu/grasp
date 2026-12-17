package engine

import (
	"testing"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"

	"gorm.io/gorm"
)

type mapSkills map[string]agentapi.Agent

func (m mapSkills) Get(name string) (agentapi.Agent, bool) {
	agent, ok := m[name]
	return agent, ok
}

func launchModelGraph() models.Graph {
	return models.Graph{
		Nodes: []models.Node{
			{ID: "input", Type: "input"},
			{ID: "predev", Type: "agent", Caps: capsClarify, Config: map[string]any{"agent_profile": "planner"}},
			{ID: "next", Type: "agent", Caps: capsClarify, Config: map[string]any{"agent_profile": "dev"}},
			{ID: "output", Type: "output"},
		},
		Edges: []models.Edge{
			{ID: "e1", Source: "input", Target: "predev"},
			{ID: "e2", Source: "predev", Target: "next"},
			{ID: "e3", Source: "next", Target: "output"},
		},
	}
}

func seedLaunchModels(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&modelconfigtest.Connection{
		ID: "conn", State: "active", ProviderID: "openai", Protocol: modelrouting.ProtocolChat,
		Models: []modelrouting.Model{
			{ID: "m1", Name: "Primary", ReasoningEfforts: []string{"low", "high"}},
			{ID: "m2", Name: "Aux", ReasoningEfforts: []string{"low", "high"}},
		},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&modelconfigtest.Configuration{
		ID: "group", Name: "Codex", Backend: "codex", State: "active",
		Binding: modelrouting.Binding{Kind: "connection", ConnectionID: "conn", ModelID: "m1", AuxiliaryModelIDs: []string{"m2"}},
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func launchAgents() mapSkills {
	binding := &modelrouting.Binding{Kind: "configuration", ConfigurationID: "group"}
	return mapSkills{
		"planner": {Name: "planner", AcpBackend: "codex", Capabilities: capsClarify, ModelBinding: binding},
		"dev":     {Name: "dev", AcpBackend: "codex", Capabilities: capsClarify, ModelBinding: binding},
	}
}

func countRuns(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&models.Run{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLaunchModelRejectsIllegalChoiceWithoutCreatingRun(t *testing.T) {
	eng, db := setupEngineGraph(t, launchModelGraph())
	seedLaunchModels(t, db)
	eng.SetAgents(launchAgents())

	_, err := eng.StartRunWithFirstMessage("wf", nil, "test", "", nil, nil, "", nil, LaunchChoice{
		Set: true, ConfigurationID: "group", ModelID: "nope", ReasoningEffort: "high",
	})
	if err == nil {
		t.Fatal("unbound model was accepted")
	}
	if countRuns(t, db) != 0 {
		t.Fatal("illegal model created a run")
	}

	_, err = eng.StartRunWithFirstMessage("wf", nil, "test", "", nil, nil, "", nil, LaunchChoice{
		Set: true, ConfigurationID: "group", ModelID: "", ReasoningEffort: "ultra",
	})
	if err == nil {
		t.Fatal("unsupported effort was accepted")
	}
	if countRuns(t, db) != 0 {
		t.Fatal("illegal effort created a run")
	}
}
