package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/notification"
	runmodule "github.com/cocofhu/grasp/internal/run"
)

type sessionExecutionFixture struct {
	inSubmit   sync.Map
	mu         sync.Mutex
	opens      []api.SessionSpec
	agents     []string
	languages  []lang.Tag
	deliveries []api.Turn
	receipts   map[string]*api.TurnResult
	artifacts  map[string]string
	complete   func(api.Turn, *api.TurnResult) error
	resultHook func(context.Context, *api.TurnResult) error
	validate   func(string, api.Turn) error
	openError  error
	loseAck    bool
	reopens    int
	closed     int
	cancelled  []bool
}

func newSessionExecutionFixture() *sessionExecutionFixture {
	return &sessionExecutionFixture{receipts: make(map[string]*api.TurnResult), artifacts: make(map[string]string)}
}

func (f *sessionExecutionFixture) CanSupplement(_ context.Context, id string, target api.TurnScope) (bool, error) {
	if _, ok := f.inSubmit.Load(target.TurnID); ok {
		return true, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.receipts[target.TurnID]
	return id == f.ID() && r != nil && r.Scope == target && !r.UserStopped && !models.WorkflowTurnStatus(r.Status).Terminal(), nil
}

func (f *sessionExecutionFixture) ValidateInput(agent string, in api.Turn) error {
	if f.validate != nil {
		return f.validate(agent, in)
	}
	return nil
}

func (f *sessionExecutionFixture) ID() string { return "shared-session" }

func (f *sessionExecutionFixture) Open(_ context.Context, spec api.SessionSpec) (api.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opens = append(f.opens, spec)
	if f.openError != nil {
		return nil, f.openError
	}
	return f, nil
}

func (f *sessionExecutionFixture) ByRun(_ context.Context, runID string) (api.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, opened := range f.opens {
		if opened.RunID == runID && f.openError == nil {
			return f, nil
		}
	}
	return nil, nil
}

func (f *sessionExecutionFixture) Get(_ context.Context, id string) (api.Session, error) {
	if id != f.ID() {
		return nil, fmt.Errorf("unknown session %q", id)
	}
	return f, nil
}

func (f *sessionExecutionFixture) UseAgent(_ context.Context, agent string, language lang.Tag) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agents = append(f.agents, agent)
	f.languages = append(f.languages, language)
	return nil
}

func (f *sessionExecutionFixture) Submit(_ context.Context, turn api.Turn) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := "turn:" + turn.RequestID
	if _, exists := f.receipts[id]; exists {
		return id, nil
	}
	// Replies can arrive before Submit has returned its fixture-specific ID.
	key := models.WorkflowDeliveryID(turn.RunID, turn.RequestID)
	f.inSubmit.Store(key, true)
	defer f.inSubmit.Delete(key)
	f.deliveries = append(f.deliveries, turn)
	result := &api.TurnResult{
		Scope:  api.TurnScope{RunID: turn.RunID, NodeID: turn.NodeID, StateRunID: turn.StateRunID, TurnID: id},
		Status: string(models.WorkflowTurnSucceeded), Completion: json.RawMessage(`{"status":"success","handoff":"check the results"}`),
	}
	if f.complete != nil {
		if err := f.complete(turn, result); err != nil {
			return "", err
		}
	}
	f.receipts[id] = result
	if f.loseAck {
		f.loseAck = false
		return "", errors.New("delivery receipt was committed before the connection closed")
	}
	return id, nil
}

func (f *sessionExecutionFixture) Result(ctx context.Context, id string) (*api.TurnResult, error) {
	f.mu.Lock()
	receipt := f.receipts[id]
	f.mu.Unlock()
	if f.resultHook != nil {
		if err := f.resultHook(ctx, receipt); err != nil {
			return nil, err
		}
	}
	return receipt, nil
}

func (f *sessionExecutionFixture) ReadArtifact(_ context.Context, ref api.ArtifactRevision) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if body, ok := f.artifacts[fmt.Sprintf("%s@%d", ref.ArtifactID, ref.Revision)]; ok {
		return body, true, nil
	}
	body, ok := f.artifacts[ref.ArtifactID]
	return body, ok, nil
}

func (*sessionExecutionFixture) Events(context.Context, int) (<-chan api.Event, func(), error) {
	return nil, nil, errors.New("workflow progression must use persisted results")
}

func (*sessionExecutionFixture) Cancel(context.Context) error { return nil }
func (f *sessionExecutionFixture) Reopen(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reopens++
	return nil
}

func (f *sessionExecutionFixture) Close(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	return nil
}

func TestWorkflowFrozenAgentLanguages(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionAuto)
	run.Graph.Nodes = append(run.Graph.Nodes, models.Node{
		ID: "second", Type: models.NodeTypeAgent, Language: string(lang.ZH),
		Config: map[string]any{"agent_profile": "next", "prompt": "Verify the plan"},
		Caps:   &models.AgentCapabilities{Interaction: models.InteractionAuto},
	})
	run.Graph.Edges[0].Target = "second"
	run.Graph.Edges = append(run.Graph.Edges, models.Edge{ID: "finish", Source: "second", Target: "output", Kind: models.EdgeSuccess})
	requireStep(t, db.Select("Graph").Updates(run).Error)
	driveRecoveredRun(t, recoveringEngine(db, sessions), run.ID)
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusCompleted, []string{"agent", "second", "output"})
	if !slices.Equal(sessions.agents, []string{"fixture", "next"}) || !slices.Equal(sessions.languages, []lang.Tag{lang.EN, lang.ZH}) {
		t.Fatalf("frozen Agent selections: %v %v", sessions.agents, sessions.languages)
	}
}

func TestSessionDefaultWorkflowRollsBackUsingFreshReviewProducts(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failures  int
		limit     int
		rollbacks int
		status    models.RunStatus
	}{
		{"repair and deliver", 1, 3, 1, models.RunStatusCompleted},
		{"exhaust rollback", 4, 3, 3, models.RunStatusFailed},
		{"custom limit", 2, 1, 1, models.RunStatusFailed},
		{"omitted limit", 4, 0, 3, models.RunStatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			graph := defaultWorkflowGraph(t)
			for i, edge := range graph.Edges {
				if edge.Kind == models.EdgeRollback {
					graph.Edges[i].MaxAttempts = tc.limit
				}
			}
			eng, db := setupEngineGraph(t, graph)
			sessions := newSessionExecutionFixture()
			eng.Sessions = sessions
			eng.SessionRecords = runmodule.NewSessionExecution(db)
			write := defaultSessionProducts(eng.store, graph, sessions, tc.failures)
			sessions.complete = write
			baseline := models.NotificationBaseline{Username: "alice", EnabledAt: time.Now().Add(-time.Minute)}
			if err := db.Create(&baseline).Error; err != nil {
				t.Fatal(err)
			}
			run := startAndConfirmSessionWorkflow(t, eng, db)
			waitRunStatus(t, db, run.ID, string(tc.status))
			waitAdmissionUntil(t, func() bool { return eng.ActiveDrivers() == 0 }, waitPollTimeout)
			assertSessionWorkflowResult(t, eng, db, run.ID, tc.status, tc.failures, tc.rollbacks)
			inbox := notification.New(db, runmodule.New(db))
			page, err := inbox.ListPage("alice", "unread", 1, 10)
			if err != nil || len(page.Items) != 1 || page.Items[0].RunID != run.ID || page.Items[0].Status != string(tc.status) || !page.Items[0].Unread {
				t.Fatalf("initiator's terminal notification: %+v, %v", page, err)
			}
			sessions.mu.Lock()
			defer sessions.mu.Unlock()
			if len(sessions.opens) != 1 || sessions.opens[0].UserID != "alice" || sessions.deliveries[0].Message.Text != "Open the health check task" {
				t.Fatalf("launch did not reuse one owned session: %+v, %+v", sessions.opens, sessions.deliveries)
			}
		})
	}
}

func startAndConfirmSessionWorkflow(t *testing.T, e *Engine, db *gorm.DB) *models.Run {
	t.Helper()
	run, err := e.StartRunFromPublishedWithFirstMessage("wf", nil, string(models.TriggerManual), "", nil, nil, "",
		&models.CompositeText{Text: "Open the health check task"}, LaunchChoice{Owner: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, run.ID, string(models.RunStatusWaitingHuman))
	if err := e.Reply(run.ID, "clarify", "", "Proceed with the plan", nil, nil, nil, true, false); err != nil {
		t.Fatal(err)
	}
	return run
}

func assertSessionWorkflowResult(t *testing.T, e *Engine, db *gorm.DB, id string, status models.RunStatus, failures, rollbacks int) {
	t.Helper()
	var saved models.Run
	if err := db.Take(&saved, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	if saved.ExecutionVersion != models.RunExecutionSession || saved.SessionID != "shared-session" || saved.Attempt != rollbacks {
		t.Fatalf("saved execution = %d, session = %q, rollbacks = %d", saved.ExecutionVersion, saved.SessionID, saved.Attempt)
	}
	visits := assertDefaultWorkflowVisits(t, db, id, failures, rollbacks, status)
	if status == models.RunStatusCompleted {
		assertDefaultWorkflowOutput(t, visits[len(visits)-1], "healthcheck passed")
	} else if _, exists := e.store.Get(id, runmodule.RunErrorArtifactName); !exists {
		t.Fatal("rollback exhaustion did not leave the run failure artifact")
	}
}

func defaultSessionProducts(store mcp.Store, graph models.Graph, sessions *sessionExecutionFixture, failures int) func(api.Turn, *api.TurnResult) error {
	reviews := make(map[uint]int)
	seenRecheck := false
	return func(turn api.Turn, receipt *api.TurnResult) error {
		node := graph.FindNode(turn.NodeID)
		if node.Caps.Clarify() && turn.Message.Text == "Open the health check task" {
			receipt.Completion = nil
			return nil
		}
		if node.ID == "test_review" && reviews[turn.StateRunID] == 0 {
			reviews[turn.StateRunID] = len(reviews) + 1
		}
		if node.ID == "test_review" && reviews[turn.StateRunID] > failures && failures > 0 && !seenRecheck {
			// The old products are still in the run artifact store. The
			// fresh visit must request them again before advancing.
			seenRecheck = true
			return nil
		}
		return saveSessionFixtureProducts(store, node, sessions, turn, receipt, reviews[turn.StateRunID] <= failures)
	}
}

func saveSessionFixtureProducts(store mcp.Store, node *models.Node, sessions *sessionExecutionFixture, turn api.Turn, receipt *api.TurnResult, fail bool) error {
	for _, write := range node.Caps.Writes {
		name, body := fakeStructured(write.Schema)
		switch write.Schema {
		case models.SchemaClarifiedRequirement:
			name, body = mcp.ClarifiedRequirementArtifactName, `{"title":"Health check","objective":"Return OK on /healthz","scope":["API"]}`
		case models.SchemaTestResult:
			body = sessionTestProduct(fail)
		}
		if name == "" {
			continue
		}
		if _, err := store.Save(turn.RunID, node.ID, name, "json", body); err != nil {
			return err
		}
		id := receipt.Scope.TurnID + ":" + name
		sessions.artifacts[id] = body
		receipt.Artifacts = append(receipt.Artifacts, api.ArtifactRevision{ArtifactID: id, Name: name, Revision: 1})
	}
	return nil
}

func sessionTestProduct(fail bool) string {
	if fail {
		return `{"summary":"test failed","passed":0,"failed":1,"cases":[{"name":"smoke","status":"failed"}]}`
	}
	return `{"summary":"healthcheck passed","passed":1,"failed":0,"cases":[{"name":"smoke","status":"passed"}],"plan_coverage":[{"plan_id":"g1","passed":true,"evidence":"smoke passed","cases":["smoke"]}]}`
}

func TestSessionWorkflowRetriesAConfirmInterruptedByTransport(t *testing.T) {
	graph := defaultWorkflowGraph(t)
	eng, db := setupEngineGraph(t, graph)
	sessions := newSessionExecutionFixture()
	eng.Sessions = sessions
	eng.SessionRecords = runmodule.NewSessionExecution(db)
	eng.SetAutoRetryMax(1)
	write := defaultSessionProducts(eng.store, graph, sessions, 0)
	sessions.complete = func(turn api.Turn, receipt *api.TurnResult) error {
		if turn.NodeID == "clarify" && turn.Message.Text == "Proceed with the plan" {
			receipt.Status = string(models.WorkflowTurnFailed)
			receipt.Reply = &api.TurnReply{Error: "Agent connection closed"}
			receipt.Completion = nil
			return nil
		}
		return write(turn, receipt)
	}
	run := startAndConfirmSessionWorkflow(t, eng, db)
	waitRunStatus(t, db, run.ID, string(models.RunStatusCompleted))
	assertSessionWorkflowResult(t, eng, db, run.ID, models.RunStatusCompleted, 0, 0)
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	var clarify []api.Turn
	for _, turn := range sessions.deliveries {
		if turn.NodeID == "clarify" {
			clarify = append(clarify, turn)
		}
	}
	if len(clarify) != 3 || clarify[1].StateRunID != clarify[2].StateRunID || clarify[1].RequestID == clarify[2].RequestID {
		t.Fatalf("confirmation retry did not stay in the same visit: %+v", clarify)
	}
}

func (f *sessionExecutionFixture) CancelTurn(_ context.Context, clearQueue bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, clearQueue)
	return nil
}

func TestCancelClarifyTurnKeepsPendingMessagesAndRejectsStaleVisits(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionClarify)
	eng := recoveringEngine(db, sessions)
	if err := eng.CancelClarifyTurn("missing", "agent"); err == nil {
		t.Fatal("missing run accepted")
	}
	if err := eng.CancelClarifyTurn(run.ID, "agent"); err == nil {
		t.Fatal("session not open")
	}
	run.SessionID = sessions.ID()
	if err := db.Save(run).Error; err != nil {
		t.Fatal(err)
	}
	if err := eng.CancelClarifyTurn(run.ID, "previous"); err == nil {
		t.Fatal("stale node could cancel the current visit")
	}
	if err := eng.CancelClarifyTurn(run.ID, "agent"); err != nil {
		t.Fatal(err)
	}
	run.SessionID = "unavailable"
	if err := db.Save(run).Error; err != nil {
		t.Fatal(err)
	}
	if err := eng.CancelClarifyTurn(run.ID, "agent"); err == nil {
		t.Fatal("unknown session accepted")
	}
	run.SessionID = sessions.ID()
	run.Status = models.RunStatusCompleted
	if err := db.Save(run).Error; err != nil {
		t.Fatal(err)
	}
	if err := eng.CancelClarifyTurn(run.ID, "agent"); err == nil {
		t.Fatal("completed run accepted")
	}
	if len(sessions.cancelled) != 1 || sessions.cancelled[0] {
		t.Fatalf("cancel requests cleared a queue or affected another visit: %v", sessions.cancelled)
	}
}

// A reference-only home message must reach the session before the first reply.
// The session pins it at turn start, using the original sender's identity.
func TestFirstMessageReferencesReachTheClarifyTurn(t *testing.T) {
	eng, db := setupEngineGraph(t, defaultWorkflowGraph(t))
	sessions := newSessionExecutionFixture()
	eng.Sessions = sessions
	eng.SessionRecords = runmodule.NewSessionExecution(db)
	ref := models.MessageReference{ID: "ref-1", Kind: models.ReferenceKindSolo, Target: "s1", Title: "Login changes", UserID: "alice"}
	msg := &models.CompositeText{References: []models.MessageReference{ref}}
	run, err := eng.StartRunFromPublishedWithFirstMessage("wf", nil, string(models.TriggerManual), "", nil, nil, "", msg, LaunchChoice{Owner: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, run.ID, string(models.RunStatusWaitingHuman))
	var stored models.Run
	if err := db.First(&stored, "id = ?", run.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Title != "@"+ref.Title || stored.FirstMessage == nil || stored.FirstMessage.ReferenceUser != ref.UserID || len(stored.FirstMessage.References) != 1 || stored.FirstMessageDeliveredAt == nil {
		t.Fatalf("reference-only opening title %q, message %+v, delivered %v", stored.Title, stored.FirstMessage, stored.FirstMessageDeliveredAt)
	}
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	if len(sessions.deliveries) != 1 || sessions.deliveries[0].NodeID != "clarify" {
		t.Fatalf("expected one clarification turn, got %+v", sessions.deliveries)
	}
	first := sessions.deliveries[0].Message
	// MessageReference.UserID is intentionally absent from JSON. The saved
	// envelope carries the sender across the database round trip.
	if first.ReferenceUser != ref.UserID || len(first.References) != 1 || first.References[0].Target != ref.Target || first.References[0].ID != ref.ID || first.References[0].Kind != ref.Kind || first.References[0].UserID != "" {
		t.Fatalf("first turn references: %+v", first)
	}
}

func TestSessionExplicitRetryRenewsExhaustedRollbacks(t *testing.T) {
	graph := defaultWorkflowGraph(t)
	for i, edge := range graph.Edges {
		if edge.KindOrDefault() == models.EdgeRollback {
			graph.Edges[i].MaxAttempts = 1
		}
	}
	eng, db := setupEngineGraph(t, graph)
	s := newSessionExecutionFixture()
	eng.Sessions = s
	eng.SessionRecords = runmodule.NewSessionExecution(db)
	// The first two failures exhaust the initial limit. The third failure,
	// after the user retries, must still return to implementation once.
	s.complete = defaultSessionProducts(eng.store, graph, s, 3)
	run := startAndConfirmSessionWorkflow(t, eng, db)
	waitRunStatus(t, db, run.ID, string(models.RunStatusFailed))
	waitAdmissionUntil(t, func() bool { return eng.ActiveDrivers() == 0 }, waitPollTimeout)
	requireStep(t, eng.ResumeFrom(run.ID, "implement"))
	waitRunStatus(t, db, run.ID, string(models.RunStatusCompleted))
	waitAdmissionUntil(t, func() bool { return eng.ActiveDrivers() == 0 }, waitPollTimeout)
	var saved models.Run
	requireStep(t, db.Take(&saved, "id = ?", run.ID).Error)
	var count int
	for _, entry := range saved.Trace {
		if entry.Event == models.TraceEventRollback {
			count++
		}
	}
	if count != 2 || saved.Attempt != 3 || saved.SessionFlow.Rollbacks["test_review:implement"] != 1 {
		t.Fatalf("history=%d attempts=%d last budget=%v", count, saved.Attempt, saved.SessionFlow.Rollbacks)
	}
}
