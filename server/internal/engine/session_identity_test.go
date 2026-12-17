package engine

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestSessionRejectsInvalidNodeIDsBeforeAdmission(t *testing.T) {
	for _, id := range []string{"", " \t ", "in", " in "} {
		graph := models.Graph{
			Nodes: []models.Node{{ID: id, Type: models.NodeTypeInput}, {ID: "out", Type: models.NodeTypeOutput}},
			Edges: []models.Edge{{ID: "next", Source: id, Target: "out"}},
		}
		if id == "in" || id == " in " {
			graph.Nodes = append(graph.Nodes, models.Node{ID: "in", Type: models.NodeTypeOutput})
		}
		eng, db := setupEngineGraph(t, graph)
		if _, err := eng.StartRunFromPublished("wf", nil, string(models.TriggerManual), nil, nil); err == nil {
			t.Fatalf("admitted invalid node ID %q", id)
		}
		var count int64
		if err := db.Model(&models.Run{}).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("run count %d, err %v", count, err)
		}
	}
}

func TestSessionInvalidLegacyVisitStopsWithoutTraceLoop(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionAuto)
	run.Graph.Nodes[0].ID, run.SessionFlow.NodeID = "", ""
	requireStep(t, db.Select("Graph", "SessionFlow").Updates(run).Error)
	eng := recoveringEngine(db, sessions)
	_, changed, err := eng.SessionRecords.Edit(t.Context(), run.ID, func(_ context.Context, r *models.Run, v *models.StateRun) (bool, error) {
		v.RunID, v.Status = r.ID, models.NodeRunStatusRunning
		r.Trace = append(r.Trace, models.TraceEntry{Event: models.TraceEventEnter})
		return true, nil
	})
	if err == nil || changed {
		t.Fatal("invalid visit committed")
	}
	driveRecoveredRun(t, eng, run.ID)
	driveRecoveredRun(t, eng, run.ID)
	saved, visit, err := eng.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if saved.Status != models.RunStatusFailed || visit.ID != 0 || len(saved.Trace) != 1 ||
		saved.Trace[0].Event != models.TraceEventExit || saved.Trace[0].Detail == "" || len(sessions.opens) != 0 {
		t.Fatalf("invalid snapshot was not terminated once: %s, visit %d, trace %+v", saved.Status, visit.ID, saved.Trace)
	}
}
