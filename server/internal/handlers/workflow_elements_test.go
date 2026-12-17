package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
)

func TestWorkflowElementsRejectedBeforeWritingOrStarting(t *testing.T) {
	for _, tc := range []struct {
		name string
		node models.NodeType
		edge models.Edge
		code string
	}{
		{"assignment", "set_var", models.Edge{}, "graph_unknown_node_type"},
		{"branch", "branch", models.Edge{}, "graph_unknown_node_type"},
		{"gate", "human_gate", models.Edge{}, "graph_unknown_node_type"},
		{"unknown node", "custom", models.Edge{}, "graph_unknown_node_type"},
		{"failure", "", models.Edge{Kind: "failure"}, "graph_edge_unsupported"},
		{"conditional", "", models.Edge{When: "true"}, "graph_edge_unsupported"},
		{"conditional rollback", "", models.Edge{Kind: "rollback", When: "x"}, "graph_edge_unsupported"},
		{"unknown edge", "", models.Edge{Kind: "custom"}, "graph_edge_unsupported"},
		{"input rollback", "", models.Edge{Kind: models.EdgeRollback}, "graph_edge_mismatch"},
		{"negative rollback limit", "", models.Edge{Kind: "rollback", MaxAttempts: -1}, "graph_rollback_limit_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			graph := minimalGraph()
			if tc.node != "" {
				graph.Nodes = append(graph.Nodes, models.Node{ID: "old", Type: tc.node})
			}
			graph.Edges[0].Kind, graph.Edges[0].When, graph.Edges[0].MaxAttempts = tc.edge.Kind, tc.edge.When, tc.edge.MaxAttempts
			check := func(operation string, w *httptest.ResponseRecorder) {
				t.Helper()
				var out struct{ Code string }
				if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Code != tc.code {
					t.Fatalf("%s: %d %s", operation, w.Code, w.Body)
				}
			}
			body := map[string]any{"name": "Old", "nodes": graph.Nodes, "edges": graph.Edges}
			check("create", h.do("POST", "/api/workflows", body))
			const id = "wf-old"
			const path = "/api/workflows/" + id
			wf := workflowtest.Definition{ID: id, Name: "Old", Graph: graph, Version: 1, PublishedVersion: 1}
			if err := h.db.Create(&wf).Error; err != nil {
				t.Fatal(err)
			}
			if err := h.db.Create(&workflowtest.Version{WorkflowID: id, Version: 1, Graph: graph}).Error; err != nil {
				t.Fatal(err)
			}
			if w := h.do("GET", path, nil); w.Code != 200 {
				t.Fatalf("must open for editing: %s", w.Body)
			}
			check("save identical graph", h.do("PUT", path, body))
			check("republish", h.do("POST", path+"/publish", nil))
			check("manual", h.do("POST", path+"/runs", map[string]any{}))
			// Repair the draft only. Both published entry points must still
			// reject the frozen graph until the fixed version is published.
			fixed := minimalGraph()
			body["nodes"], body["edges"] = fixed.Nodes, fixed.Edges
			if w := h.do("PUT", path, body); w.Code != 200 {
				t.Fatalf("repair: %d %s", w.Code, w.Body)
			}
			check("home", h.do("POST", path+"/runs", map[string]any{"publishedSnapshot": true, "firstMessage": map[string]any{"text": "hello"}}))
			key := createAPIKey(t, h, id, "test")
			check("v1", requestV1(h, "POST", "/v1/workflows/"+id+"/runs", key, "{}", nil))
			var count int64
			if err := h.db.Model(&models.Run{}).Where("workflow_id = ?", id).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("runs after rejection: %d %v", count, err)
			}
			if w := h.do("POST", path+"/publish", nil); w.Code != 200 {
				t.Fatalf("publish repaired graph: %d %s", w.Code, w.Body)
			}
		})
	}
}
