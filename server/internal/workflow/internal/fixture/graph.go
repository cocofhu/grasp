package fixture

import workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"

// ValidGraph returns a minimal valid workflow with an input and an output.
func ValidGraph() workflowgraph.Graph {
	const inputID, outputID = "in", "out"
	return workflowgraph.Graph{
		Nodes: []workflowgraph.Node{
			{ID: inputID, Type: workflowgraph.NodeTypeInput, Label: "Start"},
			{ID: outputID, Type: workflowgraph.NodeTypeOutput, Label: "End"},
		},
		Edges: []workflowgraph.Edge{{ID: "e1", Source: inputID, Target: outputID}},
	}
}
