package engine

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	runmodule "github.com/cocofhu/grasp/internal/run"
)

type partialReviewCase struct {
	name              string
	failed            bool
	noCompletion      bool
	supplementOnly    bool
	notDispatched     bool
	nudges, rollbacks int
}

func TestSessionPartialReviewVerdict(t *testing.T) {
	for _, tc := range []partialReviewCase{
		{name: "failed test cannot be replaced by a nudge", failed: true, nudges: 2, rollbacks: 1},
		{name: "failed test with nudges disabled", failed: true, rollbacks: 1},
		{name: "passing test still needs the missing review", nudges: 2},
		{name: "failed test without completion", failed: true, noCompletion: true, nudges: 2, rollbacks: 1},
		{name: "passing test without completion", noCompletion: true, nudges: 2},
		{name: "supplement vetoes an absent primary", supplementOnly: true, failed: true, nudges: 2, rollbacks: 1},
		{name: "a passing supplement cannot supply the primary", supplementOnly: true, nudges: 2},
		{name: "failed supplement vetoes dispatch retry", supplementOnly: true, notDispatched: true, failed: true, rollbacks: 1},
		{name: "passing supplement allows dispatch retry", supplementOnly: true, notDispatched: true},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc partialReviewCase) admitSupplement(e *Engine, in api.Turn, out *api.TurnResult) error {
	// A supplement can be admitted before primary preparation fails.
	if tc.notDispatched {
		out.Status, out.Completion, out.NotDispatched = string(models.WorkflowTurnFailed), nil, true
	}
	return e.ReplyToVisit(in.StateRunID, in.RunID, in.NodeID, "extra", "test again", nil, nil, nil, false, false)
}

func (tc partialReviewCase) run(t *testing.T) {
	graph := defaultWorkflowGraph(t)
	review := graph.FindNode("test_review")
	review.Config["nudgeRetries"] = tc.nudges
	e, db := setupEngineGraph(t, graph)
	if tc.notDispatched {
		e.SetAutoRetryMax(1)
	}
	s := newSessionExecutionFixture()
	e.Sessions = s
	e.SessionRecords = runmodule.NewSessionExecution(db)
	write := defaultSessionProducts(e.store, graph, s, 0)
	var reviews []uint
	var testID string
	s.complete = func(in api.Turn, out *api.TurnResult) error {
		if in.NodeID != review.ID {
			return write(in, out)
		}
		if tc.supplementOnly && in.AllowCompletion && len(reviews) == 0 {
			return tc.admitSupplement(e, in, out)
		}
		reviews = append(reviews, in.StateRunID)
		name := mcp.TestResultArtifactName
		if len(reviews) == 1 {
			if tc.noCompletion || !in.AllowCompletion {
				out.Completion = nil
			}
			body := sessionTestProduct(tc.failed)
			id, err := e.store.Save(in.RunID, in.NodeID, name, "json", body)
			if err != nil {
				return err
			}
			testID = id
			s.artifacts[id+"@1"] = body
			out.Artifacts = []api.ArtifactRevision{{ArtifactID: id, Name: name, Revision: 1}}
			return nil
		}
		// A follow-up and a fresh review would both supply passing results.
		// Only a fresh visit after repair may supersede a failed verdict.
		if err := write(in, out); err != nil {
			return err
		}
		for i, ref := range out.Artifacts {
			if ref.Name == name {
				s.artifacts[testID+"@2"] = s.artifacts[ref.ArtifactID]
				out.Artifacts[i] = api.ArtifactRevision{ArtifactID: testID, Name: name, Revision: 2}
			}
		}
		return nil
	}
	run := startAndConfirmSessionWorkflow(t, e, db)
	var saved models.Run
	waitAdmissionUntil(t, func() bool {
		return db.Select("status").Take(&saved, "id = ?", run.ID).Error == nil && saved.Status.IsTerminal() && e.ActiveDrivers() == 0
	}, waitPollTimeout)
	s.mu.Lock()
	defer s.mu.Unlock()
	if saved.Status != models.RunStatusCompleted || len(reviews) != 2 || (reviews[0] != reviews[1]) != tc.failed {
		t.Fatalf("terminal status = %s, review visits = %v", saved.Status, reviews)
	}
	assertSessionWorkflowResult(t, e, db, run.ID, models.RunStatusCompleted, tc.rollbacks, tc.rollbacks)
	if tc.failed {
		var first models.StateRun
		requireStep(t, db.Take(&first, reviews[0]).Error)
		want := prompts.Text(graph.LanguageOf(review), prompts.VerdictTestsFailed, prompts.Args{"Failed": 1})
		if first.Error != want {
			t.Fatalf("first verdict = %q, want %q", first.Error, want)
		}
	}
}

func TestSessionSupplementVerdict(t *testing.T) {
	for _, tc := range []struct {
		name                                                  string
		primaryFailure, supplementalFailure, failedCompletion bool
		want                                                  models.RunStatus
	}{
		{"both pass", false, false, false, models.RunStatusCompleted},
		{"supplement vetoes delivery", false, true, false, models.RunStatusFailed},
		{"primary veto survives", true, false, false, models.RunStatusFailed},
		{"failed completion survives", false, false, true, models.RunStatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
			run.Graph.FindNode("agent").Caps.Writes = writes(true, models.SchemaTestResult)
			requireStep(t, db.Select("Graph").Updates(run).Error)
			e := recoveringEngine(db, s)
			s.complete = func(in api.Turn, out *api.TurnResult) error {
				revision := len(s.deliveries)
				fail := tc.supplementalFailure
				if in.AllowCompletion {
					fail = tc.primaryFailure
					if tc.failedCompletion {
						out.Completion = []byte(`{"status":"failed"}`)
					}
					requireStep(t, e.ReplyToVisit(in.StateRunID, run.ID, "agent", "extra", "test again", nil, nil, nil, false, false))
				} else {
					out.Completion = nil
				}
				s.artifacts[fmt.Sprintf("tests@%d", revision)] = sessionTestProduct(fail)
				out.Artifacts = []api.ArtifactRevision{{ArtifactID: "tests", Name: mcp.TestResultArtifactName, Revision: revision}}
				return nil
			}
			driveRecoveredRun(t, e, run.ID)
			nodes := []string{"agent"}
			if tc.want == models.RunStatusCompleted {
				nodes = append(nodes, "output")
			}
			assertRecoveredSessionNodes(t, db, run.ID, tc.want, nodes)
			if len(s.deliveries) != 2 {
				t.Fatalf("unexpected deliveries: %d", len(s.deliveries))
			}
		})
	}
}

func TestSessionRetryPlanReadWithoutRedelivery(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionAuto)
	run.Graph.FindNode("agent").Caps.Writes = writes(true, models.SchemaTestResult)
	requireStep(t, db.Select("Graph").Updates(run).Error)
	e := recoveringEngine(db, s)
	_, err := e.store.Save(run.ID, "plan", mcp.PlanArtifactName, "json", `{"goals":[{"id":"g1","title":"A"}]}`)
	requireStep(t, err)
	s.complete = func(_ api.Turn, out *api.TurnResult) error {
		s.artifacts["result"] = `{"summary":"ok","passed":1,"failed":0,"cases":[{"name":"smoke","status":"passed"}]}`
		out.Artifacts = []api.ArtifactRevision{{ArtifactID: "result", Name: mcp.TestResultArtifactName, Revision: 1}}
		return nil
	}
	fault := errors.New("transient plan read error")
	injected := false
	requireStep(t, db.Callback().Query().After("gorm:query").Register("test:plan_read", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*models.Artifact)
		if !injected && ok && row.Name == mcp.PlanArtifactName {
			injected = true
			_ = tx.AddError(fault)
		}
	}))
	if err := e.sessionDriver().Drive(t.Context(), run.ID); !errors.Is(err, fault) {
		t.Fatalf("plan lookup: %v", err)
	}
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusRunning, []string{"agent"})
	driveRecoveredRun(t, recoveringEngine(db, s), run.ID)
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusFailed, []string{"agent"})
	if len(s.deliveries) != 1 {
		t.Fatal("replayed the Agent while retrying a plan read")
	}
}

func TestSessionNextClarificationOpensWithHandoff(t *testing.T) {
	db, run, s := sessionRecoveryFixture(t, models.InteractionClarify)
	next := *run.Graph.FindNode("agent")
	next.ID = "next"
	next.Config = map[string]any{"prompt": "Ask about scope", "agent_profile": "second"}
	run.Graph.Nodes = append(run.Graph.Nodes, next)
	run.Graph.Edges[0].Target = "next"
	run.Graph.Edges = append(run.Graph.Edges, models.Edge{ID: "finish", Source: "next", Target: "output", Kind: models.EdgeSuccess})
	requireStep(t, db.Select("Graph").Updates(run).Error)
	e := recoveringEngine(db, s)
	driveRecoveredRun(t, e, run.ID)
	requireStep(t, e.Reply(run.ID, "agent", "confirm", "", nil, nil, nil, true, false))
	requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
	driveRecoveredRun(t, e, run.ID)
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusWaitingHuman, []string{"agent", "next"})
	requireStep(t, db.Model(run).Update("status", models.RunStatusRunning).Error)
	driveRecoveredRun(t, recoveringEngine(db, s), run.ID)
	if len(s.deliveries) != 3 {
		t.Fatalf("expected one opening for the second Agent, got %d total deliveries", len(s.deliveries))
	}
	turn := s.deliveries[2]
	if turn.AllowCompletion || turn.NodeID != "next" || turn.Message.Text == run.FirstMessage.Text || !strings.Contains(turn.Instruction, "Ask about scope") || !strings.Contains(turn.Instruction, "check the results") {
		t.Fatalf("invalid second opening: %+v", turn)
	}
	current, _, err := e.SessionRecords.Read(t.Context(), run.ID)
	requireStep(t, err)
	if !current.SessionFlow.Turns[0].IsControl() {
		t.Fatal("generated opening presented as user text")
	}
}

func TestSessionSupplementFailureRequiresFreshReviewBeforeDelivery(t *testing.T) {
	graph := defaultWorkflowGraph(t)
	e, db := setupEngineGraph(t, graph)
	s := newSessionExecutionFixture()
	e.Sessions = s
	e.SessionRecords = runmodule.NewSessionExecution(db)
	write := defaultSessionProducts(e.store, graph, s, 0)
	var firstReview uint
	s.complete = func(in api.Turn, out *api.TurnResult) error {
		if in.NodeID != "test_review" {
			return write(in, out)
		}
		if firstReview == 0 {
			firstReview = in.StateRunID
			if err := e.ReplyToVisit(firstReview, in.RunID, in.NodeID, "extra", "run another test", nil, nil, nil, false, false); err != nil {
				return err
			}
		}
		if in.AllowCompletion {
			return write(in, out)
		}
		name := mcp.TestResultArtifactName
		body := sessionTestProduct(true)
		id, err := e.store.Save(in.RunID, in.NodeID, name, "json", body)
		if err != nil {
			return err
		}
		s.artifacts[id] = body
		out.Artifacts = []api.ArtifactRevision{{ArtifactID: id, Name: name, Revision: 2}}
		out.Completion = nil
		return nil
	}
	run := startAndConfirmSessionWorkflow(t, e, db)
	waitRunStatus(t, db, run.ID, string(models.RunStatusCompleted))
	waitAdmissionUntil(t, func() bool { return e.ActiveDrivers() == 0 }, waitPollTimeout)
	assertSessionWorkflowResult(t, e, db, run.ID, models.RunStatusCompleted, 1, 1)
}
