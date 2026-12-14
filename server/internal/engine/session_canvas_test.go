package engine

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

// Playwright asserts this topology against the editor's actual save request.
func TestSessionCanvasReviewRollback(t *testing.T) {
	data, err := os.ReadFile("testdata/canvas_default.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"saved template", "legacy fail outlet"} {
		t.Run(name, func(t *testing.T) {
			var graph models.Graph
			if err := json.Unmarshal(data, &graph); err != nil {
				t.Fatal(err)
			}
			builtin := defaultWorkflowGraph(t)
			for i := range graph.Nodes {
				node := &graph.Nodes[i]
				node.Config, node.Caps = builtin.FindNode(node.ID).Config, builtin.FindNode(node.ID).Caps
			}
			if name == "legacy fail outlet" {
				for i := range graph.Edges {
					if graph.Edges[i].SourceHandle == "fail" {
						graph.Edges[i].Kind, graph.Edges[i].MaxAttempts = "", 0
					}
				}
			}
			eng, db := setupEngineGraph(t, graph)
			sessions := newSessionExecutionFixture()
			eng.Sessions = sessions
			sessions.complete = defaultSessionProducts(eng.store, graph, sessions, 1)
			run := startAndConfirmSessionWorkflow(t, eng, db)
			waitRunStatus(t, db, run.ID, string(models.RunStatusCompleted))
			var visits []models.StateRun
			if err := db.Where("run_id = ?", run.ID).Order("id").Find(&visits).Error; err != nil {
				t.Fatal(err)
			}
			var path []string
			for _, visit := range visits {
				path = append(path, visit.NodeID)
			}
			want := []string{"input", "clarify", "implement", "test_review", "implement", "test_review", "output"}
			if !slices.Equal(path, want) || visits[3].Status != models.NodeRunStatusFailed ||
				visits[5].Status != models.NodeRunStatusCompleted || visits[4].Iteration != 2 {
				t.Fatalf("unexpected review path %v", path)
			}
		})
	}
}

func TestSessionRollbackCannotSkipReview(t *testing.T) {
	for _, target := range []string{"output", "deliver", "duplicate"} {
		t.Run(target, func(t *testing.T) {
			db, r, s := sessionRecoveryFixture(t, models.InteractionAuto)
			graph := defaultWorkflowGraph(t)
			for i, edge := range graph.Edges {
				if edge.KindOrDefault() != models.EdgeRollback {
					continue
				}
				if target == "duplicate" {
					graph.Edges = append(graph.Edges, models.Edge{ID: "legacy", Source: edge.Source, SourceHandle: "fail", Target: "clarify"})
				} else {
					if graph.FindNode(target) == nil {
						t.Fatalf("fixture missing %s", target)
					}
					graph.Edges[i].Target = target
				}
				break
			}
			if graph.Validate() == nil {
				t.Fatal("invalid rollback accepted")
			}
			r.Graph, r.SessionFlow.NodeID = graph, "test_review"
			requireStep(t, db.Select("Graph", "SessionFlow").Updates(r).Error)
			e := recoveringEngine(db, s)
			driveRecoveredRun(t, e, r.ID)
			state, _, err := e.SessionRecords.Read(t.Context(), r.ID)
			requireStep(t, err)
			if state.Status != models.RunStatusFailed || len(s.deliveries) != 0 {
				t.Fatalf("recovery status=%v submissions=%d", state.Status, len(s.deliveries))
			}
		})
	}
}
