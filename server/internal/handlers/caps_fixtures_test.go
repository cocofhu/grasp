package handlers_test

import "github.com/cocofhu/grasp/internal/models"

var (
	testClarifyCaps = &models.AgentCapabilities{
		Interaction: models.InteractionClarify,
		Tools:       []string{models.ToolAskQuestion, models.ToolSetPreview},
		Reads:       []string{"*"},
		Writes: []models.ProductWrite{
			{Schema: models.SchemaClarifiedRequirement, Required: true}, {Schema: models.SchemaPlan, Required: true},
		},
	}
	testPreviewCaps = &models.AgentCapabilities{
		Interaction: models.InteractionAuto,
		Tools:       []string{models.ToolSetPreview},
		Reads:       []string{"*"},
	}
	testReviewCaps = &models.AgentCapabilities{
		Interaction: models.InteractionAuto,
		Reads:       []string{"*"},
		Writes:      []models.ProductWrite{{Schema: models.SchemaResearch, Required: true}},
	}
	testAutoCaps = &models.AgentCapabilities{Interaction: models.InteractionAuto, Reads: []string{"*"}}
)

// dialogueGraph gives launch requests a reachable recipient for firstMessage.
func dialogueGraph() models.Graph {
	return models.Graph{
		Nodes: []models.Node{
			{ID: "in", Type: models.NodeTypeInput},
			{ID: "ask", Type: models.NodeTypeAgent, Config: map[string]any{"agent_profile": "planner"}, Caps: testClarifyCaps.Clone()},
			{ID: "out", Type: models.NodeTypeOutput},
		},
		Edges: []models.Edge{{ID: "e1", Source: "in", Target: "ask"}, {ID: "e2", Source: "ask", Target: "out"}},
	}
}
