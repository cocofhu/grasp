package engine

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/engine/internal/sessionexec"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	runmodule "github.com/cocofhu/grasp/internal/run"
)

func requireStep(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestOpeningMessageRequiresReachableDialogue(t *testing.T) {
	graph := launchModelGraph()
	graph.FindNode("predev").Caps = &models.AgentCapabilities{Interaction: models.InteractionAuto}
	if got := sessionexec.OpeningRecipient(graph); got == nil || got.ID != "next" {
		t.Fatalf("expected the later dialogue, got %+v", got)
	}
	// A detached dialogue cannot receive the opening message.
	graph.Edges[1].Target = "output"
	e, db := setupEngineGraph(t, graph)
	for _, start := range []func() error{
		func() error {
			_, err := e.StartRunWithFirstMessage("wf", nil, "manual", "", nil, nil, "", &models.CompositeText{Text: "build this"}, LaunchChoice{Owner: "alice"})
			return err
		},
		func() error {
			_, err := e.StartRunFromPublishedWithFirstMessage("wf", nil, "manual", "", nil, nil, "", &models.CompositeText{Images: []models.PromptImage{{Ref: "blob:input"}}}, LaunchChoice{Owner: "alice"})
			return err
		},
	} {
		var issue *apperr.Error
		if err := start(); !errors.As(err, &issue) || issue.Code != apperr.LaunchMessageNoDialogue || countRuns(t, db) != 0 {
			t.Fatalf("invalid opening created a run or returned the wrong error: %v", err)
		}
	}
}

func TestSessionAutomaticInputIsPrivate(t *testing.T) {
	db, r, s := sessionRecoveryFixture(t, models.InteractionAuto)
	const mark = "synthetic private value"
	r.Graph.FindNode("agent").Config["prompt"] = "Work with {{vars.example}}"
	requireStep(t, db.Select("Graph").Updates(r).Error)
	requireStep(t, db.Create(&models.RunVariable{RunID: r.ID, Name: "example", Secret: true, Value: models.CompositeText{
		Text: mark, Images: []models.PromptImage{{Ref: "blob:private", MimeType: "image/png"}},
	}}).Error)
	driveRecoveredRun(t, recoveringEngine(db, s), r.ID)
	if len(s.deliveries) != 1 {
		t.Fatal("expected one automatic input")
	}
	got := s.deliveries[0]
	if got.Message.Text == "" || strings.Contains(got.Message.Text, mark) || len(got.Message.Images) != 0 ||
		!strings.Contains(got.Instruction, mark) || len(got.InstructionImages) != 1 {
		t.Fatal("automatic data did not stay private")
	}
}

func TestSessionClarifyFirstTurnContext(t *testing.T) {
	for _, mode := range []string{"opening", "reply", "confirm"} {
		t.Run(mode, func(t *testing.T) {
			db, r, s := sessionRecoveryFixture(t, models.InteractionClarify)
			node := r.Graph.FindNode("agent")
			node.Config["prompt"] = "Original instruction {{vars.photo}}"
			user := models.CompositeText{Text: "User text", Images: []models.PromptImage{{Ref: "blob:user", MimeType: "image/png"}}, References: []models.MessageReference{{ID: "chosen"}}}
			r.FirstMessage = nil
			if mode == "opening" {
				r.FirstMessage = &user
			}
			requireStep(t, db.Select("FirstMessage", "Graph").Updates(r).Error)
			requireStep(t, db.Create(&models.RunVariable{RunID: r.ID, Name: "photo", Value: models.CompositeText{Text: "example", Images: []models.PromptImage{{Ref: "blob:variable", MimeType: "image/png"}}}}).Error)
			e := recoveringEngine(db, s)
			driveRecoveredRun(t, e, r.ID)
			if mode != "opening" {
				requireStep(t, e.Reply(r.ID, "agent", "first", user.Text, user.Images, nil, user.References, mode == "confirm", false))
				requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
				driveRecoveredRun(t, e, r.ID)
			}
			if len(s.deliveries) != 1 {
				t.Fatal("expected a single turn")
			}
			in := s.deliveries[0]
			if !strings.Contains(in.Instruction, "Original instruction example") || len(in.InstructionImages) != 1 || in.InstructionImages[0].Ref != "blob:variable" ||
				in.Message.Text != user.Text || len(in.Message.Images) != 1 || in.Message.Images[0].Ref != "blob:user" || len(in.Message.References) != 1 || in.Message.References[0].ID != "chosen" {
				t.Fatal("lost prompt, images, message or reference")
			}
			if strings.Contains(in.Instruction, prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowConfirm, nil)) != (mode == "confirm") {
				t.Fatal("incorrect confirmation instruction")
			}
		})
	}
}

func invalidSkill(_ string, in api.Turn) error {
	if in.Message.Text == "/skill" {
		return apperr.New(http.StatusBadRequest, apperr.SkillRequired, "missing skill", nil)
	}
	return nil
}

func TestSessionCommandValidationBeforeAdmission(t *testing.T) {
	e, db := setupEngineGraph(t, defaultWorkflowGraph(t))
	s := newSessionExecutionFixture()
	s.validate = invalidSkill
	e.Sessions = s
	e.SessionRecords = runmodule.NewSessionExecution(db)
	if _, err := e.StartRunFromPublishedWithFirstMessage("wf", nil, string(models.TriggerManual), "", nil, nil, "", &models.CompositeText{Text: "/skill"}, LaunchChoice{Owner: "alice"}); err == nil {
		t.Fatal("bad opening accepted")
	}
	var count int64
	requireStep(t, db.Model(&models.Run{}).Count(&count).Error)
	if count != 0 {
		t.Fatal("bad opening persisted")
	}
	r, err := e.StartRunFromPublishedWithFirstMessage("wf", nil, string(models.TriggerManual), "", nil, nil, "", nil, LaunchChoice{Owner: "alice"})
	requireStep(t, err)
	waitRunStatus(t, db, r.ID, string(models.RunStatusWaitingHuman))
	if err := e.Reply(r.ID, "clarify", "bad", "/skill", nil, nil, nil, false, false); err == nil {
		t.Fatal("bad reply accepted")
	}
	before, _, err := e.SessionRecords.Read(t.Context(), r.ID)
	requireStep(t, err)
	if len(before.SessionFlow.Turns) != 0 || before.Status != models.RunStatusWaitingHuman {
		t.Fatal("invalid reply modified the queue")
	}
	requireStep(t, e.Reply(r.ID, "clarify", "valid", "normal input", nil, nil, nil, false, false))
	waitRunStatus(t, db, r.ID, string(models.RunStatusWaitingHuman))
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.deliveries) != 1 || s.deliveries[0].Message.Text != "normal input" {
		t.Fatal("normal input did not reach the Agent")
	}
}

func TestSessionRetiresPersistedInvalidInput(t *testing.T) {
	db, r, s := sessionRecoveryFixture(t, models.InteractionClarify)
	r.FirstMessage = nil
	requireStep(t, db.Select("FirstMessage").Updates(r).Error)
	e := recoveringEngine(db, s)
	driveRecoveredRun(t, e, r.ID)
	// Reproduce commands admitted before the validator was installed.
	for _, text := range []string{"/skill", "valid"} {
		requireStep(t, e.Reply(r.ID, "agent", text, text, nil, nil, nil, false, false))
	}
	s.complete = func(turn api.Turn, _ *api.TurnResult) error { return invalidSkill("", turn) }
	requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
	driveRecoveredRun(t, e, r.ID)
	state, _, err := e.SessionRecords.Read(t.Context(), r.ID)
	requireStep(t, err)
	turns := state.SessionFlow.Turns
	if state.Status != models.RunStatusWaitingHuman || len(turns) != 2 || !turns[0].Settled || turns[0].Failure == "" || turns[0].Input != nil || !turns[1].Settled || turns[1].TurnID == "" {
		t.Fatalf("unexpected outbox %+v", turns)
	}
	if len(s.deliveries) != 2 || s.deliveries[1].Message.Text != "valid" || !strings.Contains(s.deliveries[1].Instruction, "Finish the plan") {
		t.Fatal("remaining input did not inherit the first instruction")
	}
	requireStep(t, e.Reply(r.ID, "agent", "/skill", "/skill", nil, nil, nil, false, false))
	driveRecoveredRun(t, e, r.ID)
	if len(s.deliveries) != 2 {
		t.Fatal("duplicate id was tried again")
	}
}

func (f *sessionExecutionFixture) SubmittedID(_ context.Context, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := "turn:" + key
	if f.receipts[id] != nil {
		return id, nil
	}
	return "", nil
}

func TestSessionCommittedReceiptAcrossDeadline(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		lostAck, late, active bool
		want                  models.RunStatus
	}{
		{"on time", false, false, false, models.RunStatusCompleted},
		{"on time without acknowledgement", true, false, false, models.RunStatusCompleted},
		{"late", false, true, false, models.RunStatusFailed},
		{"unfinished", false, false, true, models.RunStatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, r, s := sessionRecoveryFixture(t, models.InteractionAuto)
			r.Graph.FindNode("agent").Config["timeout"] = 1
			requireStep(t, db.Select("Graph").Updates(r).Error)
			s.loseAck = tc.lostAck
			stopped := errors.New("stopped after submit")
			s.resultHook = func(context.Context, *api.TurnResult) error { return stopped }
			e := recoveringEngine(db, s)
			if err := e.sessionDriver().Drive(t.Context(), r.ID); err == nil || (!tc.lostAck && !errors.Is(err, stopped)) {
				t.Fatalf("expected interruption: %v", err)
			}
			_, v, err := e.SessionRecords.Read(t.Context(), r.ID)
			requireStep(t, err)
			start := time.Now().Add(-3 * time.Minute)
			requireStep(t, db.Model(&v).Update("started_at", start).Error)
			for _, receipt := range s.receipts {
				receipt.StartedAt = start
				receipt.SettledAt = start.Add(10 * time.Second)
				if tc.late {
					receipt.SettledAt = start.Add(2 * time.Minute)
				}
				if tc.active {
					receipt.Status = string(models.WorkflowTurnRunning)
				}
			}
			polls := 0
			s.resultHook = func(context.Context, *api.TurnResult) error { polls++; return nil }
			driveRecoveredRun(t, recoveringEngine(db, s), r.ID)
			state, _, err := e.SessionRecords.Read(t.Context(), r.ID)
			requireStep(t, err)
			if polls != 1 || state.Status != tc.want || len(s.deliveries) != 1 {
				t.Fatalf("status %s, polls %d, deliveries %d", state.Status, polls, len(s.deliveries))
			}
		})
	}
}

func TestSessionReorderedArtifactsAtConfirmation(t *testing.T) {
	db, r, s := sessionRecoveryFixture(t, models.InteractionClarify)
	e := recoveringEngine(db, s)
	driveRecoveredRun(t, e, r.ID)
	for _, text := range []string{"A", "B", "confirm"} {
		requireStep(t, e.Reply(r.ID, "agent", text, text, nil, nil, nil, text == "confirm", false))
	}
	requireStep(t, db.Model(r).Update("status", models.RunStatusRunning).Error)
	// B ran before A. The engine observes the receipts in submission order.
	s.complete = func(in api.Turn, out *api.TurnResult) error {
		if revision := map[string]int{"A": 2, "B": 1}[in.Message.Text]; revision != 0 {
			out.Artifacts = []api.ArtifactRevision{{ArtifactID: "one-plan", Name: "plan.json", Revision: revision}}
		}
		return nil
	}
	var selected int
	d := e.sessionDriver()
	d.Products = func(_ context.Context, now models.Run, _ *models.Node) ([]sessionexec.Product, error) {
		selected = now.SessionFlow.Products["plan.json"].Revision
		return nil, nil
	}
	requireStep(t, d.Drive(t.Context(), r.ID))
	if selected != 2 {
		t.Fatalf("confirm selected revision %d", selected)
	}
}
