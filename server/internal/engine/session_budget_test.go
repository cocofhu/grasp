package engine

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSessionClarifyBudgetAcrossRestarts(t *testing.T) {
	for _, tc := range []struct {
		name    string
		final   time.Duration
		running bool
		want    models.RunStatus
	}{
		{"completed within remaining time", 19 * time.Second, false, models.RunStatusCompleted},
		{"late confirmation", 21 * time.Second, false, models.RunStatusFailed},
		{"still generating", 21 * time.Second, true, models.RunStatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, run, sessions := sessionRecoveryFixture(t, models.InteractionClarify)
			run.Graph.FindNode("agent").Config["timeout"] = 1
			requireStep(t, db.Select("Graph").Updates(run).Error)
			// Two short turns more than a day apart, both settled before
			// the next driver read. Only 20s remain to process confirmation.
			for i := range 2 {
				e := recoveringEngine(db, sessions)
				if i != 0 {
					requireStep(t, e.Reply(run.ID, "agent", "next", "More details", nil, nil, nil, false, false))
					requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
				}
				sessions.complete = func(_ api.Turn, r *api.TurnResult) error {
					r.StartedAt = time.Now().Add(-time.Duration(2-i) * 36 * time.Hour)
					r.SettledAt = r.StartedAt.Add(20 * time.Second)
					return nil
				}
				driveRecoveredRun(t, e, run.ID)
				saved, _, err := e.SessionRecords.Read(t.Context(), run.ID)
				requireStep(t, err)
				if saved.Status != models.RunStatusWaitingHuman || saved.SessionFlow.AgentElapsed != time.Duration(i+1)*20*time.Second {
					t.Fatalf("turn %d: %s, spent %v", i, saved.Status, saved.SessionFlow.AgentElapsed)
				}
			}
			e := recoveringEngine(db, sessions)
			requireStep(t, e.Reply(run.ID, "agent", "confirm", "Proceed", nil, nil, nil, true, false))
			requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
			sessions.complete = func(_ api.Turn, r *api.TurnResult) error {
				r.StartedAt = time.Now().Add(-tc.final)
				if tc.running {
					r.Status = string(models.WorkflowTurnRunning)
				} else {
					r.SettledAt = r.StartedAt.Add(tc.final)
				}
				return nil
			}
			driveRecoveredRun(t, recoveringEngine(db, sessions), run.ID)
			saved, _, err := e.SessionRecords.Read(t.Context(), run.ID)
			requireStep(t, err)
			if saved.Status != tc.want || len(sessions.deliveries) != 3 {
				t.Fatalf("status %s, deliveries %d", saved.Status, len(sessions.deliveries))
			}
			if tc.want == models.RunStatusCompleted && saved.SessionFlow.AgentElapsed != 0 {
				t.Fatalf("new visit inherited %v", saved.SessionFlow.AgentElapsed)
			}
		})
	}
}

func TestSessionPlatformBudgetExcludesPreparation(t *testing.T) {
	for _, tc := range []struct {
		name             string
		hardCap, elapsed time.Duration
		timeout          *int
		want             models.RunStatus
	}{
		{"short turn after slow preparation", time.Hour, time.Minute, nil, models.RunStatusCompleted},
		{"custom cap", time.Hour, 2 * time.Hour, nil, models.RunStatusFailed},
		{"zero uses cap", time.Hour, 2 * time.Hour, new(0), models.RunStatusFailed},
		{"default cap", 0, 25 * time.Hour, nil, models.RunStatusFailed},
		{"explicit override", time.Hour, 2 * time.Hour, new(180), models.RunStatusCompleted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, run, sessions := sessionRecoveryFixture(t, models.InteractionAuto)
			if tc.timeout != nil {
				run.Graph.FindNode("agent").Config["timeout"] = *tc.timeout
			}
			early := time.Now().Add(-72 * time.Hour)
			visit := models.StateRun{RunID: run.ID, NodeID: "agent", NodeType: models.NodeTypeAgent,
				Iteration: 1, Status: models.NodeRunStatusRunning, StartedAt: &early}
			requireStep(t, db.Create(&visit).Error)
			run.SessionID, run.SessionFlow.VisitID = sessions.ID(), visit.ID
			requireStep(t, db.Select("Graph", "SessionID", "SessionFlow").Updates(run).Error)
			e := recoveringEngine(db, sessions)
			e.AgentNodeHardCap = tc.hardCap
			sessions.complete = func(_ api.Turn, r *api.TurnResult) error {
				r.SettledAt = time.Now()
				r.StartedAt = r.SettledAt.Add(-tc.elapsed)
				return nil
			}
			driveRecoveredRun(t, e, run.ID)
			saved, _, err := e.SessionRecords.Read(t.Context(), run.ID)
			requireStep(t, err)
			if saved.Status != tc.want || len(sessions.deliveries) != 1 {
				t.Fatalf("status %s, deliveries %d", saved.Status, len(sessions.deliveries))
			}
		})
	}
}

func TestSessionBudgetFollowsReorderedWorker(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionClarify)
	run.Graph.FindNode("agent").Config["timeout"] = 1
	requireStep(t, db.Select("Graph").Updates(run).Error)
	e := recoveringEngine(db, sessions)
	driveRecoveredRun(t, e, run.ID)
	for _, text := range []string{"queued", "running"} {
		requireStep(t, e.Reply(run.ID, "agent", text, text, nil, nil, nil, false, false))
	}
	requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
	sessions.complete = func(in api.Turn, r *api.TurnResult) error {
		r.Status = string(models.WorkflowTurnQueued)
		if in.Message.Text == "running" {
			r.Status = string(models.WorkflowTurnRunning)
			r.StartedAt = time.Now().Add(-2 * time.Minute)
		}
		return nil
	}
	driveRecoveredRun(t, recoveringEngine(db, sessions), run.ID)
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusFailed, []string{"agent"})
	if len(sessions.deliveries) != 3 {
		t.Fatalf("queued work consumed the budget before the active turn: %d deliveries", len(sessions.deliveries))
	}
}
