package engine

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestSessionSuccessCycleDeniedAtEveryEntry(t *testing.T) {
	g := models.Graph{
		Nodes: []models.Node{{ID: "in", Type: "input"}, {ID: "a", Type: "agent"}, {ID: "b", Type: "agent"}, {ID: "out", Type: "output"}},
		Edges: []models.Edge{{Source: "in", Target: "a"}, {Source: "a", Target: "b"}, {Source: "b", Target: "a"}},
	}
	e, db := setupEngineGraph(t, g)
	first := &models.CompositeText{Text: "start"}
	assertRejected := func(r *models.Run, err error) {
		t.Helper()
		var issue *prompts.Error
		if r != nil || !errors.As(err, &issue) || issue.Key != prompts.GraphSuccessCycle {
			t.Fatalf("unexpected launch: run=%v err=%v", r, err)
		}
	}
	assertRejected(e.StartRun("wf", nil, "manual"))
	assertRejected(e.StartRunFromPublishedWithFirstMessage("wf", nil, "manual", "", nil, nil, "", first, LaunchChoice{}))
	assertRejected(e.StartRunFromPublished("wf", nil, "api", nil, nil, "alice"))
	var count int64
	requireStep(t, db.Model(&models.Run{}).Count(&count).Error)
	if count != 0 {
		t.Fatalf("created %d cyclic runs", count)
	}
}

func TestSessionSuccessCycleOnRecovery(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
	run.Graph.Nodes = append(run.Graph.Nodes, models.Node{ID: "in", Type: models.NodeTypeInput})
	run.Graph.Edges = []models.Edge{{Source: "in", Target: "agent"}, {Source: "agent", Target: "agent"}}
	visit := models.StateRun{RunID: run.ID, NodeID: "agent", NodeType: models.NodeTypeAgent, Status: models.NodeRunStatusRunning, Iteration: 1}
	requireStep(t, db.Create(&visit).Error)
	run.SessionFlow.VisitID = visit.ID
	requireStep(t, db.Select("Graph", "SessionFlow").Updates(run).Error)
	e := recoveringEngine(db, s)
	driveRecoveredRun(t, e, run.ID)
	saved, v, err := e.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if saved.Status != models.RunStatusFailed || v.Status != models.NodeRunStatusFailed || v.Error == "" || len(s.opens) != 0 || len(s.deliveries) != 0 {
		t.Fatalf("resumed cycle: %+v %+v", saved.SessionFlow, v)
	}
}

func TestSessionPersistedSuccessBudget(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
	// Simulate a cursor restored at the limit, independently of graph checks.
	run.SessionFlow.SuccessSteps = len(run.Graph.Nodes) - 1
	requireStep(t, db.Select("SessionFlow").Updates(run).Error)
	e := recoveringEngine(db, s)
	driveRecoveredRun(t, e, run.ID)
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusFailed, []string{"agent"})
	requireStep(t, e.ResumeFrom(run.ID, "agent"))
	r, _, err := e.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if r.SessionFlow.SuccessSteps != 0 {
		t.Fatal("manual retry did not reset the success budget")
	}
}
