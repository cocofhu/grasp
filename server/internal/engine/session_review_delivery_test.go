package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSessionFirstClarificationNeedsDispatch(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		home, queued, unsent bool
	}{
		{"home", true, false, true}, {"manual", false, false, true}, {"home queued", true, true, true}, {"manual queued", false, true, true}, {"uncertain", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, r, s := sessionRecoveryFixture(t, models.InteractionClarify)
			if !tc.home {
				r.FirstMessage = nil
			}
			r.Graph.FindNode("agent").Config["prompt"] = "Task {{vars.hidden}}"
			requireStep(t, db.Select("FirstMessage", "Graph").Updates(r).Error)
			value := models.CompositeText{Text: "private-seed", Images: []models.PromptImage{{Ref: "blob:secret", MimeType: "image/png"}}}
			requireStep(t, db.Create(&models.RunVariable{RunID: r.ID, Name: "hidden", Value: value, Secret: true}).Error)
			e := recoveringEngine(db, s)
			send := func(key string) {
				requireStep(t, e.Reply(r.ID, "agent", key, key, nil, nil, nil, false, false))
				requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
			}
			if !tc.home {
				driveRecoveredRun(t, e, r.ID)
				send("initial")
			}
			errDisconnected := errors.New("interrupted after acknowledgement")
			s.complete = func(_ api.Turn, out *api.TurnResult) error {
				out.Completion = nil
				if len(s.deliveries) == 1 {
					out.Status = string(models.WorkflowTurnFailed)
					out.NotDispatched = tc.unsent
				}
				return nil
			}
			s.resultHook = func(context.Context, *api.TurnResult) error { return errDisconnected }
			if err := e.sessionDriver().Drive(t.Context(), r.ID); !errors.Is(err, errDisconnected) {
				t.Fatalf("expected interruption: %v", err)
			}
			s.resultHook = nil
			e = recoveringEngine(db, s)
			requireStep(t, db.Model(&models.RunVariable{}).Where("run_id = ?", r.ID).Select("Value").Updates(models.RunVariable{Value: models.CompositeText{Text: "changed"}}).Error)
			if !tc.queued {
				driveRecoveredRun(t, e, r.ID)
			}
			send("replacement")
			driveRecoveredRun(t, e, r.ID)
			send("later")
			driveRecoveredRun(t, e, r.ID)
			verifyClarificationDispatch(t, s.deliveries, tc.unsent)
		})
	}
}

func verifyClarificationDispatch(t *testing.T, got []api.Turn, unsent bool) {
	t.Helper()
	if len(got) != 3 {
		t.Fatalf("submissions: %d", len(got))
	}
	first, next, later := got[0], got[1], got[2]
	if next.Message.Text != "replacement" || len(next.Message.Images) != 0 || first.RequestID == next.RequestID || later.Instruction != "" || len(later.InstructionImages) > 0 {
		t.Fatal("user message replayed or task sent twice")
	}
	if unsent {
		if !strings.Contains(next.Instruction, "private-seed") || next.Instruction != first.Instruction || len(next.InstructionImages) != 1 || next.InstructionImages[0].Ref != "blob:secret" {
			t.Fatal("missing frozen task or variable image")
		}
	} else if next.Instruction != "" || len(next.InstructionImages) != 0 {
		t.Fatal("uncertain delivery replayed")
	}
}

func TestSessionExplicitFailureBeforeMissingProducts(t *testing.T) {
	for _, limit := range []int{0, 2} {
		db, r, s := sessionRecoveryFixture(t, models.InteractionAuto)
		node := r.Graph.FindNode("agent")
		node.Config["nudgeRetries"] = limit
		node.Caps.Writes = writes(true, models.SchemaTestResult, models.SchemaReview)
		requireStep(t, db.Select("Graph").Updates(r).Error)
		s.complete = func(_ api.Turn, out *api.TurnResult) error {
			out.Completion = json.RawMessage(`{"status":"failed","error":"review machine offline"}`)
			return nil
		}
		e := recoveringEngine(db, s)
		driveRecoveredRun(t, e, r.ID)
		assertRecoveredSessionNodes(t, db, r.ID, models.RunStatusFailed, []string{"agent"})
		var visit models.StateRun
		requireStep(t, db.Take(&visit, "run_id = ?", r.ID).Error)
		if visit.Error != "review machine offline" || len(s.deliveries) != 1 {
			t.Fatalf("limit=%d message=%q calls=%d", limit, visit.Error, len(s.deliveries))
		}
	}
}

func TestSessionWorkingBranchFromSingleRepository(t *testing.T) {
	for _, tc := range []struct {
		name, branches, want string
		multi                bool
	}{
		{"map", `{"app":"feature/work"}`, "feature/work", false},
		{"encoded", `"{\"app\":\"feature/work\"}"`, "feature/work", false},
		{"other", `{"other":"feature/work"}`, "older", false},
		{"multiple", `{"app":"feature/work","b":"feature/second"}`, "older", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, r, s := sessionRecoveryFixture(t, models.InteractionAuto)
			r.Repos = []models.SessionRepo{{Name: "Application", RepoDirName: "app", Branch: "main"}}
			r.Branch = "older"
			if tc.multi {
				r.Repos = append(r.Repos, models.SessionRepo{RepoDirName: "b"})
			}
			requireStep(t, db.Select("Repos", "Branch").Updates(r).Error)
			s.complete = func(_ api.Turn, out *api.TurnResult) error {
				out.Completion = json.RawMessage(`{"status":"success","outputs":{"branches":` + tc.branches + `}}`)
				return nil
			}
			driveRecoveredRun(t, recoveringEngine(db, s), r.ID)
			var saved models.Run
			requireStep(t, db.Take(&saved, "id = ?", r.ID).Error)
			if saved.Branch != tc.want || saved.Status != models.RunStatusCompleted {
				t.Fatalf("saved branch=%q status=%v", saved.Branch, saved.Status)
			}
		})
	}
}
