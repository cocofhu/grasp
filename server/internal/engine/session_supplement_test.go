package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSessionReviewReadFailureRetriesOriginalReceipt(t *testing.T) {
	db, r, s := sessionRecoveryFixture(t, models.InteractionAuto)
	e := recoveringEngine(db, s)
	s.complete = func(_ api.Turn, out *api.TurnResult) error {
		if len(s.deliveries) == 1 {
			out.Completion = []byte(`{"status":"failed","error":"review failed"}`)
		}
		return nil
	}
	fault := errors.New("cannot read review artifact")
	s.resultHook = func(context.Context, *api.TurnResult) error { return fault }
	if err := e.sessionDriver().Drive(t.Context(), r.ID); !errors.Is(err, fault) {
		t.Fatalf("first read: %v", err)
	}
	s.resultHook = nil
	driveRecoveredRun(t, e, r.ID)
	assertRecoveredSessionNodes(t, db, r.ID, models.RunStatusFailed, []string{"agent"})
	if len(s.deliveries) != 1 {
		t.Fatal("read failure prompted the Agent again")
	}
}

func TestSessionStoppedAutomaticWaitsForExplicitRetry(t *testing.T) {
	db, r, s := sessionRecoveryFixture(t, models.InteractionAuto)
	e := recoveringEngine(db, s)
	s.complete = func(_ api.Turn, out *api.TurnResult) error {
		if len(s.deliveries) == 1 {
			out.Status = string(models.WorkflowTurnStopped)
			out.UserStopped = true
			out.Completion = nil
		}
		return nil
	}
	driveRecoveredRun(t, e, r.ID)
	e = recoveringEngine(db, s)
	driveRecoveredRun(t, e, r.ID)
	assertRecoveredSessionNodes(t, db, r.ID, models.RunStatusFailed, []string{"agent"})
	if len(s.deliveries) != 1 {
		t.Fatal("replayed a user stop")
	}
	requireStep(t, e.ResumeFrom(r.ID, "agent"))
	requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
	driveRecoveredRun(t, e, r.ID)
	state, _, err := e.SessionRecords.Read(t.Context(), r.ID)
	requireStep(t, err)
	if len(s.deliveries) != 2 || state.Status != models.RunStatusCompleted {
		t.Fatalf("explicit retry: %d submissions, %s", len(s.deliveries), state.Status)
	}
}

func TestSessionLocalCommandsKeepInitialInstruction(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		db, r, s := sessionRecoveryFixture(t, models.InteractionClarify)
		r.FirstMessage = nil
		requireStep(t, db.Select("FirstMessage").Updates(r).Error)
		e := recoveringEngine(db, s)
		driveRecoveredRun(t, e, r.ID)
		s.complete = func(in api.Turn, out *api.TurnResult) error {
			if strings.HasPrefix(in.Message.Text, "/") {
				out.Completion = nil
				out.NotDispatched = true
			}
			return nil
		}
		for _, txt := range []string{"/new", "/compact", "user input"} {
			requireStep(t, e.Reply(r.ID, "agent", txt, txt, nil, nil, nil, confirm && txt == "user input", false))
		}
		requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
		driveRecoveredRun(t, e, r.ID)
		if len(s.deliveries) != 3 || !strings.Contains(s.deliveries[2].Instruction, "Finish the plan") || s.deliveries[2].AllowCompletion != confirm {
			t.Fatalf("lost private instruction before confirm=%v", confirm)
		}
	}
}

func TestSessionAutomaticSupplementDrainsBeforeTransition(t *testing.T) {
	db, r, s := sessionRecoveryFixture(t, models.InteractionAuto)
	e := recoveringEngine(db, s)
	s.complete = func(in api.Turn, out *api.TurnResult) error {
		if len(s.deliveries) == 1 {
			if err := e.Reply(r.ID, "agent", "confirm", "finish", nil, nil, nil, true, false); err == nil {
				t.Fatal("automatic confirmation accepted")
			}
			if err := e.ReplyToVisit(in.StateRunID+1, r.ID, "agent", "wrong", "stale", nil, nil, nil, false, false); err == nil {
				t.Fatal("stale visit accepted")
			}
			for range 2 {
				requireStep(t, e.Reply(r.ID, "agent", "add", "new requirement", nil, nil, nil, false, false))
			}
		} else {
			if in.AllowCompletion || in.Instruction != "" || in.Message.Text != "new requirement" || in.StateRunID != s.deliveries[0].StateRunID {
				t.Fatal("supplement escaped the visit or acquired completion authority")
			}
			out.Completion = []byte(`{"status":"failed"}`)
		}
		return nil
	}
	driveRecoveredRun(t, e, r.ID)
	assertRecoveredSessionNodes(t, db, r.ID, models.RunStatusCompleted, []string{"agent", "output"})
	if len(s.deliveries) != 2 {
		t.Fatalf("got %d deliveries", len(s.deliveries))
	}
}

func TestSessionAutomaticRejectsLateSupplement(t *testing.T) {
	for _, status := range []models.WorkflowTurnStatus{models.WorkflowTurnStopped, models.WorkflowTurnSucceeded} {
		t.Run(string(status), func(t *testing.T) {
			db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
			e := recoveringEngine(db, s)
			want := models.RunStatusCompleted
			if status == models.WorkflowTurnStopped {
				want = models.RunStatusFailed
				s.complete = func(_ api.Turn, r *api.TurnResult) error {
					r.Status, r.UserStopped, r.Completion = string(status), true, nil
					return nil
				}
			}
			observed := false
			s.resultHook = func(_ context.Context, receipt *api.TurnResult) error {
				s.resultHook = nil
				observed = true
				if err := e.ReplyToVisit(receipt.Scope.StateRunID, run.ID, "agent", "late", "change", nil, nil, nil, false, false); err == nil {
					t.Fatal("accepted a new request after the controlling turn ended")
				}
				return nil
			}
			driveRecoveredRun(t, e, run.ID)
			final, _, err := e.SessionRecords.Read(t.Context(), run.ID)
			requireStep(t, err)
			if !observed || len(s.deliveries) != 1 || final.Status != want {
				t.Fatalf("observed=%t submissions=%d final=%s", observed, len(s.deliveries), final.Status)
			}
		})
	}
}

type supplementBudgetCase struct {
	name           string
	primary, extra time.Duration
	live           bool
	want           models.RunStatus
}

func TestSessionAutomaticSupplementBudgetAfterRestart(t *testing.T) {
	for _, tc := range []supplementBudgetCase{
		{"within limit", 50 * time.Second, 9 * time.Second, false, models.RunStatusCompleted},
		{"exhausted", 59 * time.Second, 10 * time.Second, true, models.RunStatusFailed},
		{"already over budget", 61 * time.Second, 0, false, models.RunStatusFailed},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc supplementBudgetCase) run(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
	e := recoveringEngine(db, s)
	e.AgentNodeHardCap = time.Minute
	end := time.Now()
	s.complete = func(in api.Turn, r *api.TurnResult) error {
		if len(s.deliveries) == 1 {
			r.SettledAt = end.Add(-tc.extra)
			r.StartedAt = r.SettledAt.Add(-tc.primary)
			return e.Reply(run.ID, "agent", "supplement", "more", nil, nil, nil, false, false)
		}
		r.Completion = nil
		r.StartedAt = end.Add(-tc.extra)
		if tc.live {
			r.Status = string(models.WorkflowTurnRunning)
		} else {
			r.SettledAt = end
		}
		return nil
	}
	interrupted := errors.New("restart before consuming supplemental receipt")
	s.resultHook = func(_ context.Context, receipt *api.TurnResult) error {
		if len(s.deliveries) == 2 {
			return interrupted
		}
		return nil
	}
	err := e.sessionDriver().Drive(t.Context(), run.ID)
	if tc.primary > time.Minute {
		requireStep(t, err)
		if len(s.deliveries) != 1 {
			t.Fatal("dispatched after timeout")
		}
		assertRecoveredSessionNodes(t, db, run.ID, tc.want, []string{"agent"})
		return
	}
	if !errors.Is(err, interrupted) {
		t.Fatalf("drive: %v", err)
	}
	saved, _, err := e.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if saved.SessionFlow.AgentElapsed != tc.primary || !saved.SessionFlow.Turns[0].VerdictPending {
		t.Fatalf("pending verdict: %+v", saved.SessionFlow)
	}
	e = recoveringEngine(db, s)
	e.AgentNodeHardCap = time.Minute
	requireStep(t, e.Reply(run.ID, "agent", "supplement", "more", nil, nil, nil, false, false))
	if err := e.Reply(run.ID, "agent", "late", "unrelated", nil, nil, nil, false, false); err == nil {
		t.Fatal("accepted after restart")
	}
	s.resultHook = nil
	driveRecoveredRun(t, e, run.ID)
	final, _, err := e.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if final.Status != tc.want || len(s.deliveries) != 2 {
		t.Fatalf("status=%s submissions=%d", final.Status, len(s.deliveries))
	}
}
