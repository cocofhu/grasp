package engine

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestSessionRetryUsesDispatchEvidence(t *testing.T) {
	for _, tc := range []struct {
		name            string
		unsent, confirm bool
		status          models.WorkflowTurnStatus
	}{
		{"preparation failed", true, false, models.WorkflowTurnFailed},
		{"first confirmation failed before dispatch", true, true, models.WorkflowTurnFailed},
		{"delivery uncertain", false, false, models.WorkflowTurnFailed},
		{"resident lost before dispatch", true, false, models.WorkflowTurnStopped},
		{"resident lost during execution", false, false, models.WorkflowTurnStopped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode := models.InteractionAuto
			if tc.confirm {
				mode = models.InteractionClarify
			}
			db, run, session := sessionRecoveryFixture(t, mode)
			run.FirstMessage = nil
			run.Graph.FindNode("agent").Config["prompt"] = "Private instruction {{vars.photo}}"
			requireStep(t, db.Select("Graph", "FirstMessage").Updates(run).Error)
			const secret = "synthetic-only-private"
			value := models.CompositeText{Text: secret, Images: []models.PromptImage{{Ref: "blob:variable", MimeType: "image/png"}}}
			requireStep(t, db.Create(&models.RunVariable{RunID: run.ID, Name: "photo", Secret: true, Value: value}).Error)
			e := recoveringEngine(db, session)
			if tc.confirm {
				driveRecoveredRun(t, e, run.ID)
				requireStep(t, e.Reply(run.ID, "agent", "ok", "Use this", []models.PromptImage{{Ref: "blob:user", MimeType: "image/png"}}, nil, nil, true, false))
				requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
			}
			session.complete = func(_ api.Turn, r *api.TurnResult) error {
				if len(session.deliveries) == 1 {
					r.Status = string(tc.status)
					r.Completion = nil
					r.NotDispatched = tc.unsent
				}
				return nil
			}
			crash := errors.New("stop after acceptance")
			session.resultHook = func(context.Context, *api.TurnResult) error { return crash }
			if err := e.sessionDriver().Drive(t.Context(), run.ID); !errors.Is(err, crash) {
				t.Fatalf("interruption: %v", err)
			}
			session.resultHook = nil
			requireStep(t, db.Model(&models.RunVariable{}).Where("run_id = ?", run.ID).Select("Value").Updates(models.RunVariable{Value: models.CompositeText{Text: "changed after admission"}}).Error)
			driveRecoveredRun(t, recoveringEngine(db, session), run.ID)
			assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusCompleted, []string{"agent", "output"})
			assertRetryDelivery(t, session.deliveries, secret, tc.unsent)
		})
	}
}

func assertRetryDelivery(t *testing.T, deliveries []api.Turn, secret string, unsent bool) {
	t.Helper()
	if len(deliveries) != 2 {
		t.Fatalf("accepted %d turns", len(deliveries))
	}
	first, next := deliveries[0], deliveries[1]
	if first.RequestID == next.RequestID || first.StateRunID != next.StateRunID || strings.Contains(next.Message.Text, secret) || !next.AllowCompletion {
		t.Fatal("retry lost identity, leaked private text or lost permission")
	}
	if unsent {
		if !strings.Contains(next.Instruction, secret) || len(next.InstructionImages) != 1 || next.Instruction != first.Instruction ||
			!reflect.DeepEqual(next.InstructionImages, first.InstructionImages) || !reflect.DeepEqual(next.Message, first.Message) {
			t.Fatal("retry lost original private instruction, images or user input")
		}
	} else if next.Instruction != "" || len(next.InstructionImages) != 0 || next.Message.Text == first.Message.Text {
		t.Fatal("uncertain delivery replayed the original request")
	}
}

type firstConfirmCase struct {
	name                      string
	confirm, stopped, unknown bool
	retries                   int
}

func TestSessionFirstConfirmTaskAfterNonDelivery(t *testing.T) {
	for _, tc := range []firstConfirmCase{
		{name: "confirm again", confirm: true},
		{name: "ordinary reply"},
		{name: "retry exhausted", retries: 1},
		{name: "stopped before dispatch", stopped: true, retries: 1},
		{name: "uncertain delivery", unknown: true},
	} {
		t.Run(tc.name, tc.checkDelivery)
	}
}

func (tc firstConfirmCase) checkDelivery(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionClarify)
	run.FirstMessage = nil
	node := run.Graph.FindNode("agent")
	node.Config["prompt"] = "Task {{vars.photo}}"
	requireStep(t, db.Select("Graph", "FirstMessage").Updates(run).Error)
	value := models.CompositeText{Text: "frozen", Images: []models.PromptImage{{Ref: "blob:variable", MimeType: "image/png"}}}
	requireStep(t, db.Create(&models.RunVariable{RunID: run.ID, Name: "photo", Value: value}).Error)
	e := recoveringEngine(db, s)
	e.SetAutoRetryMax(tc.retries)
	driveRecoveredRun(t, e, run.ID)
	send := func(key, text string, confirm bool) {
		t.Helper()
		requireStep(t, e.Reply(run.ID, "agent", key, text, nil, nil, nil, confirm, false))
		requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
		driveRecoveredRun(t, e, run.ID)
	}
	s.complete = func(_ api.Turn, out *api.TurnResult) error {
		out.Status, out.Completion = string(models.WorkflowTurnFailed), nil
		out.NotDispatched, out.UserStopped = !tc.unknown, tc.stopped
		return nil
	}
	send("first", "", true)
	want := 1
	if !tc.stopped {
		want += tc.retries
	}
	if len(s.deliveries) != want {
		t.Fatalf("got %d confirmations, want %d", len(s.deliveries), want)
	}
	s.complete = nil
	requireStep(t, db.Model(&models.RunVariable{}).Where("run_id = ?", run.ID).Select("Value").Updates(models.RunVariable{Value: models.CompositeText{Text: "changed"}}).Error)
	e = recoveringEngine(db, s)
	send("second", "new message", tc.confirm)
	if len(s.deliveries) != want+1 {
		t.Fatal("missing replacement message")
	}
	next := s.deliveries[want]
	suffix := prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowConfirm, nil)
	if next.Message.Text != "new message" || next.AllowCompletion != tc.confirm || strings.Contains(next.Instruction, suffix) != tc.confirm {
		t.Fatal("previous confirmation or user input leaked into the next message")
	}
	if tc.unknown {
		if next.Instruction != "" || len(next.InstructionImages) != 0 {
			t.Fatal("replayed a possibly dispatched task")
		}
	} else if !strings.Contains(next.Instruction, "Task frozen") || !reflect.DeepEqual(next.InstructionImages, value.Images) || strings.Count(next.Instruction, suffix) > 1 {
		t.Fatal("missing frozen task or duplicated confirmation")
	}
	if !tc.confirm {
		send("later", "follow up", false)
		if len(s.deliveries) != want+2 || s.deliveries[want+1].Instruction != "" || len(s.deliveries[want+1].InstructionImages) != 0 {
			t.Fatal("transferred the task more than once")
		}
	}
}

func TestSessionBudgetChargesOnlyDispatchedTime(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionAuto)
	run.Graph.FindNode("agent").Config["timeout"] = 1
	requireStep(t, db.Select("Graph").Updates(run).Error)
	sessions.complete = func(_ api.Turn, r *api.TurnResult) error {
		r.StartedAt = time.Now().Add(-20 * time.Second)
		r.SettledAt = r.StartedAt.Add(20 * time.Second)
		return nil
	}
	driveRecoveredRun(t, recoveringEngine(db, sessions), run.ID)
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusCompleted, []string{"agent", "output"})
}

func TestSessionInterruptedConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		user, withdrawn, outcome bool
	}{
		{name: "user stop requires new authorization", user: true},
		{name: "queued withdrawal requires new authorization", withdrawn: true},
		{name: "restart can retry"},
		{name: "committed completion wins", user: true, outcome: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, run, s := sessionRecoveryFixture(t, models.InteractionClarify)
			e := recoveringEngine(db, s)
			driveRecoveredRun(t, e, run.ID)
			confirm := func(key string) {
				t.Helper()
				requireStep(t, e.Reply(run.ID, "agent", key, "confirm", nil, nil, nil, true, false))
				requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
			}
			const first = "f060b13b-86c8-4002-8bd8-dc549df9370f"
			confirm(first)
			crash := errors.New("restart before engine settlement")
			s.resultHook = func(_ context.Context, r *api.TurnResult) error {
				if tc.user {
					requireStep(t, e.CancelClarifyTurn(run.ID, "agent"))
				}
				r.Status = string(models.WorkflowTurnStopped)
				r.NotDispatched = tc.withdrawn
				r.UserStopped = tc.withdrawn || len(s.cancelled) != 0 && !s.cancelled[0]
				if !tc.outcome {
					r.Completion = nil
				}
				return crash
			}
			if err := e.sessionDriver().Drive(t.Context(), run.ID); !errors.Is(err, crash) {
				t.Fatalf("interrupt: %v", err)
			}
			s.resultHook = nil
			e = recoveringEngine(db, s)
			driveRecoveredRun(t, e, run.ID)
			if (tc.user || tc.withdrawn) && !tc.outcome {
				assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusWaitingHuman, []string{"agent"})
				if len(s.deliveries) != 2 {
					t.Fatalf("unexpected automatic confirmation: %d deliveries", len(s.deliveries))
				}
				e = recoveringEngine(db, s)
				requireStep(t, e.ReplyToVisit(s.deliveries[0].StateRunID, run.ID, "agent", first, "confirm", nil, nil, nil, true, false))
				assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusWaitingHuman, []string{"agent"})
				confirm("6303cde2-d405-44ae-9bbd-4d7479c5f65c")
				driveRecoveredRun(t, e, run.ID)
			}
			assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusCompleted, []string{"agent", "output"})
			want := 3
			if tc.outcome {
				want = 2
			}
			if len(s.deliveries) != want {
				t.Fatalf("got %d turns, want %d", len(s.deliveries), want)
			}
		})
	}
}

func TestSessionMissingRouteCannotReportCompletion(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
	run.Graph.Edges = nil
	requireStep(t, db.Select("Graph").Updates(run).Error)
	driveRecoveredRun(t, recoveringEngine(db, s), run.ID)
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusFailed, []string{"agent"})
	var saved models.Run
	var visit models.StateRun
	requireStep(t, db.Take(&saved, "id = ?", run.ID).Error)
	requireStep(t, db.Take(&visit, "run_id = ?", run.ID).Error)
	if saved.Progress >= 1 || visit.Status != models.NodeRunStatusFailed || visit.Error == "" {
		t.Fatal("orphaned success reported completion")
	}
}
