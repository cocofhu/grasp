package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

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
