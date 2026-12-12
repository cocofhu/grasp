package engine

import (
	"github.com/cocofhu/grasp/internal/models"
)

func clarifyOnlyGraph() models.Graph {
	return models.Graph{
		Nodes: []models.Node{
			{ID: "input", Type: "input"},
			{ID: "predev", Type: "agent", Caps: capsClarify, Config: map[string]any{"agent_profile": "planner"}},
			{ID: "output", Type: "output"},
		},
		Edges: []models.Edge{
			{ID: "e1", Source: "input", Target: "predev"},
			{ID: "e2", Source: "predev", Target: "output"},
		},
	}
}
