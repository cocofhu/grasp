package runview

import (
	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/models"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
)

// GraphNodes shapes a graph's nodes for the frontend canvas. Global
// variables are injected into the input node config so the inspector / output
// panels render them. Shared by the workflow editor and the run detail view so
// a run renders against the exact graph snapshot it executed.
//
// A run snapshot includes the Agent's effective language, including the
// default for runs stored before language snapshots were introduced.
func GraphNodes(g models.Graph, runSnapshot bool) []gin.H {
	nodes := make([]gin.H, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		cfg := map[string]any{}
		for k, v := range n.Config {
			cfg[k] = v
		}
		if n.Type == models.NodeTypeInput && len(g.Variables) > 0 {
			cfg["variables"] = g.Variables
		}
		node := gin.H{
			"id": n.ID, "type": n.Type, "label": n.Label,
			"position": n.Position, "config": cfg, "checkpoint": n.Checkpoint,
		}
		if n.Caps != nil {
			node["caps"] = n.Caps
		}
		if runSnapshot && n.Type == models.NodeTypeAgent {
			node["language"] = n.EffectiveLanguage()
		}
		nodes = append(nodes, node)
	}
	return nodes
}

// GraphEdges is the run graph's transitions. Nil is an empty list so
// inbox-context always carries an array, including when the graph has none.
func GraphEdges(g models.Graph) []models.Edge {
	if len(g.Edges) == 0 {
		return []models.Edge{}
	}
	return g.Edges
}

// PublishedSnapshot returns the editor version used by the home page.
func PublishedSnapshot(wf workflowapi.Definition, published []*workflowapi.Version) gin.H {
	if wf.PublishedVersion <= 0 || len(published) == 0 || published[0] == nil {
		return nil
	}
	snap := published[0]
	if snap.Version != wf.PublishedVersion {
		return nil
	}
	return gin.H{
		"version": snap.Version, "name": snap.Name, "description": snap.Description,
		"nodes": GraphNodes(snap.Graph, false), "edges": snap.Graph.Edges, "language": snap.Graph.Language,
	}
}
