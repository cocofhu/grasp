package engine

import (
	"encoding/json"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

func TestNodeDispatchPayloads(t *testing.T) {
	e := &Engine{}
	c := &execCtx{
		run:   &models.Run{ID: "node-characterization"},
		graph: models.Graph{Nodes: []models.Node{{Type: models.NodeTypeAgent, Language: string(lang.EN)}}},
		vars:  map[string]any{"validated": "original input", "score": float64(7)},
	}
	for _, tc := range []struct {
		node models.Node
		want string
	}{
		{models.Node{ID: "input", Type: models.NodeTypeInput}, `{"status":"completed","markdown":"Input validated.","outputs":{"score":7,"validated":"original input"},"handle":"","error":""}`},
		{models.Node{ID: "output", Type: models.NodeTypeOutput}, `{"status":"completed","markdown":"Workflow complete.","outputs":{"outputCards":[],"results":null},"handle":"","error":""}`},
		{models.Node{ID: "branch", Type: models.NodeTypeBranch, Config: map[string]any{"cases": []any{
			"invalid",
			map[string]any{"id": " ", "when": "default"},
			map[string]any{"id": "bad-expr", "when": "vars.score == "},
			map[string]any{"id": " selected ", "when": "vars.score > 5"},
			map[string]any{"id": "later", "when": "default"},
		}}}, `{"status":"completed","markdown":"Matched branch #4 (selected)","outputs":{"matched":"selected"},"handle":"selected","error":""}`},
		{models.Node{ID: "agent", Type: models.NodeTypeAgent, Language: string(lang.EN), Config: map[string]any{"agent_profile": "Example"}}, `{"status":"failed","markdown":"Execution failed: Agent Example declares no capabilities","outputs":null,"handle":"","error":"Agent Example declares no capabilities"}`},
		{models.Node{ID: "unknown", Type: models.NodeType("unsupported")}, `{"status":"failed","markdown":"Execution failed: Unknown node type \"unsupported\"","outputs":null,"handle":"","error":"Unknown node type \"unsupported\""}`},
	} {
		t.Run(tc.node.ID, func(t *testing.T) {
			oc := e.executeNode(c, &tc.node)
			wire, err := json.Marshal(struct {
				Status   models.NodeRunStatus `json:"status"`
				Markdown string               `json:"markdown"`
				Outputs  map[string]any       `json:"outputs"`
				Handle   string               `json:"handle"`
				Error    string               `json:"error"`
			}{oc.status, oc.outputMd, oc.outputs, oc.handle, oc.err})
			if err != nil {
				t.Fatal(err)
			}
			if string(wire) != tc.want {
				t.Fatalf("node outcome = %s, want %s", wire, tc.want)
			}
		})
	}
}
