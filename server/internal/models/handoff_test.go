package models

import "testing"

func TestHandoffTargetsFollowSuccessAndRollback(t *testing.T) {
	g := Graph{
		Nodes: []Node{
			{ID: "impl", Type: NodeTypeAgent, Label: "Implement"},
			{ID: "review", Type: NodeTypeAgent},
			{ID: "deliver", Type: NodeTypeAgent, Label: "Deliver"},
			{ID: "output", Type: NodeTypeOutput},
		},
		Edges: []Edge{
			{Source: "review", Target: "deliver"},
			{Source: "review", Target: "deliver", Kind: EdgeSuccess},
			{Source: "review", Target: "impl", Kind: EdgeRollback},
			{Source: "review", Target: "review", Kind: EdgeRollback},
			{Source: "review", Target: "missing"},
			{Source: "deliver", Target: "output"},
		},
	}
	got := g.HandoffTargets(g.FindNode("review"))
	if len(got) != 2 || got[0].NodeID != "deliver" || got[0].Outlet != "success" || got[0].Label != "Deliver" || got[1].NodeID != "impl" || got[1].Outlet != "rollback" {
		t.Fatalf("targets = %+v", got)
	}
	if out := g.HandoffTargets(g.FindNode("deliver")); len(out) != 0 {
		t.Fatalf("unexpected handoff to output: %+v", out)
	}
}

func TestHandoffTargetsKeepDistinctVerdictOutlets(t *testing.T) {
	g := Graph{
		Nodes: []Node{{ID: "review", Type: NodeTypeAgent}, {ID: "agent", Type: NodeTypeAgent}},
		Edges: []Edge{
			{Source: "review", Target: "agent", SourceHandle: "pass"},
			{Source: "review", Target: "agent", SourceHandle: "fail", Kind: EdgeRollback},
		},
	}
	got := g.HandoffTargets(g.FindNode("review"))
	if len(got) != 2 || got[0].Outlet != "pass" || got[1].Outlet != "fail" {
		t.Fatalf("verdicts = %+v", got)
	}
}

func TestHandoffTargetsNilNode(t *testing.T) {
	if got := (Graph{}).HandoffTargets(nil); got != nil {
		t.Fatalf("nil node targets = %+v", got)
	}
}
