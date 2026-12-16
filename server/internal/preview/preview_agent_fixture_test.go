package preview_test

import (
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/models"
)

var (
	testReviewCaps = &models.AgentCapabilities{
		Interaction: models.InteractionAuto,
		Tools:       []string{models.ToolSetPreview},
		Reads:       []string{"*"},
		Writes:      []models.ProductWrite{{Schema: models.SchemaResearch, Required: true}},
	}
	testAutoCaps = &models.AgentCapabilities{Interaction: models.InteractionAuto, Reads: []string{"*"}}
)

func agentNode(id, label string, caps *models.AgentCapabilities) models.Node {
	return models.Node{ID: id, Type: "agent", Label: label, Caps: caps}
}

type fakeAgentLookup map[string]agentapi.Agent

func (f fakeAgentLookup) Get(name string) (agentapi.Agent, bool) {
	a, ok := f[name]
	return a, ok
}
