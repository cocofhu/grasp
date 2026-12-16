package engine

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	runmodule "github.com/cocofhu/grasp/internal/run"
)

func TestSessionConfirmSourceSurvivesHandoff(t *testing.T) {
	defaultText := prompts.Text("en", prompts.EngineConfirmAndContinue, nil)
	for _, tc := range []struct {
		name        string
		input       models.CompositeText
		annotations []models.ReactAnnotation
		generated   bool
	}{
		{name: "empty", generated: true},
		{name: "text", input: models.CompositeText{Text: "Keep existing records"}},
		{name: "same words", input: models.CompositeText{Text: defaultText}},
		{name: "attachment", input: models.CompositeText{Images: []models.PromptImage{{Ref: "blob:user", MimeType: "image/png"}}}},
		{name: "reference", input: models.CompositeText{References: []models.MessageReference{{ID: "picked"}}}},
		{name: "annotation", annotations: []models.ReactAnnotation{{Selector: "button"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, r, s := sessionRecoveryFixture(t, models.InteractionClarify)
			e := recoveringEngine(db, s)
			driveRecoveredRun(t, e, r.ID)
			requireStep(t, e.Reply(r.ID, "agent", "", tc.input.Text, tc.input.Images, tc.annotations, tc.input.References, true, false))
			queued, visit, err := e.SessionRecords.Read(t.Context(), r.ID)
			requireStep(t, err)
			if queued.SessionFlow.Turns[1].IsControl() != tc.generated {
				t.Fatal("wrong source before delivery")
			}
			requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
			driveRecoveredRun(t, recoveringEngine(db, s), r.ID)
			sent := s.deliveries[1]
			want := tc.input.Text
			if tc.generated {
				want = defaultText
			}
			if !sent.AllowCompletion || sent.Message.Text != want ||
				len(sent.Message.Images) != len(tc.input.Images) || len(sent.Message.References) != len(tc.input.References) ||
				len(sent.Annotations) != len(tc.annotations) {
				t.Fatal("confirmation lost its content or completion permission")
			}
			stored, _, err := e.SessionRecords.Read(t.Context(), r.ID)
			requireStep(t, err)
			controls, ok := stored.SessionFlow.ControlTurns[visit.ID]
			if stored.Status != models.RunStatusCompleted || !ok || slices.Contains(controls, "turn:"+sent.RequestID) != tc.generated {
				t.Fatalf("archived controls %v, generated=%t", controls, tc.generated)
			}
		})
	}
}

func TestSessionConfirmAfterRejectedOpening(t *testing.T) {
	db, r, s := sessionRecoveryFixture(t, models.InteractionClarify)
	r.FirstMessage.Text = "/skill"
	requireStep(t, db.Select("FirstMessage").Updates(r).Error)
	s.complete = func(in api.Turn, _ *api.TurnResult) error { return invalidSkill("", in) }
	e := recoveringEngine(db, s)
	driveRecoveredRun(t, e, r.ID)
	requireStep(t, e.Reply(r.ID, "agent", "", "", nil, nil, nil, true, false))
	requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
	driveRecoveredRun(t, recoveringEngine(db, s), r.ID)
	stored, _, err := e.SessionRecords.Read(t.Context(), r.ID)
	requireStep(t, err)
	visit := s.deliveries[0].StateRunID
	id := "turn:" + models.WorkflowReplyRequest(visit, models.WorkflowConfirmKey(1))
	if stored.Status != models.RunStatusCompleted || len(s.receipts) != 1 || s.receipts[id] == nil ||
		!slices.Equal(stored.SessionFlow.ControlTurns[visit], []string{id}) {
		t.Fatalf("one rejected input and one generated confirmation, got %v", stored.SessionFlow.ControlTurns)
	}
}

func TestSessionRetryBeforeReceiptKeepsVisitIdentity(t *testing.T) {
	db, r, s := sessionRecoveryFixture(t, models.InteractionAuto)
	e := recoveringEngine(db, s)
	e.SetAutoRetryMax(0)
	s.complete = func(api.Turn, *api.TurnResult) error {
		return apperr.New(http.StatusConflict, apperr.SessionError, "unavailable", nil)
	}
	driveRecoveredRun(t, e, r.ID)
	waitRunStatus(t, db, r.ID, string(models.RunStatusFailed))
	s.complete = nil
	requireStep(t, e.ResumeFrom(r.ID, "agent"))
	requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
	driveRecoveredRun(t, recoveringEngine(db, s), r.ID)
	waitRunStatus(t, db, r.ID, string(models.RunStatusCompleted))
	var visits []models.StateRun
	requireStep(t, db.Where("run_id = ? AND node_id = ?", r.ID, "agent").Order("id").Find(&visits).Error)
	if len(visits) != 2 || visits[0].Status != models.NodeRunStatusFailed || visits[1].Status != models.NodeRunStatusCompleted || visits[1].Iteration != 2 {
		t.Fatal("missing failed visit or successful retry")
	}
	if len(s.receipts) != 1 {
		t.Fatalf("receipts = %d", len(s.receipts))
	}
	for _, receipt := range s.receipts {
		if receipt.Scope.StateRunID != visits[1].ID {
			t.Fatal("receipt does not belong to the new visit")
		}
	}
}

func TestSessionClarifyRunListWhileReplying(t *testing.T) {
	db, r, s := sessionRecoveryFixture(t, models.InteractionClarify)
	service := runmodule.New(db)
	check := func(want models.NodeState) {
		t.Helper()
		runs, _, err := service.ListPageByTags(nil, "", nil, 1, 20)
		requireStep(t, err)
		got := service.CurrentNodes(runs)[r.ID]
		if got.Kind != runmodule.CurrentKindClarify || got.State != want {
			t.Fatalf("current node %+v, want clarify %s", got, want)
		}
	}
	e := recoveringEngine(db, s)
	s.complete = func(api.Turn, *api.TurnResult) error {
		check(models.NodeStateRunning)
		return nil
	}
	driveRecoveredRun(t, e, r.ID)
	check(models.NodeStateWaitingHuman)
	requireStep(t, e.Reply(r.ID, "agent", "next", "Include records", nil, nil, nil, false, false))
	requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
	check(models.NodeStateRunning)
	s.complete = func(_ api.Turn, result *api.TurnResult) error {
		result.Status = string(models.WorkflowTurnRunning)
		return nil
	}
	observed := false
	s.resultHook = func(_ context.Context, result *api.TurnResult) error {
		check(models.NodeStateBusy)
		observed = true
		result.Status = string(models.WorkflowTurnSucceeded)
		return nil
	}
	driveRecoveredRun(t, recoveringEngine(db, s), r.ID)
	if !observed {
		t.Fatal("no reply was generated")
	}
	check(models.NodeStateWaitingHuman)
}
