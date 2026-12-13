package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/models"
	runmodule "github.com/cocofhu/grasp/internal/run"
)

func sessionRecoveryFixture(t *testing.T, interaction models.Interaction) (*gorm.DB, *models.Run, *sessionExecutionFixture) {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "workflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	graph := models.Graph{
		Nodes: []models.Node{
			{ID: "agent", Type: models.NodeTypeAgent, Language: "en", Config: map[string]any{"agent_profile": "fixture", "prompt": "Finish the plan"}, Caps: &models.AgentCapabilities{Interaction: interaction}},
			{ID: "output", Type: models.NodeTypeOutput},
		},
		Edges: []models.Edge{{ID: "next", Source: "agent", Target: "output", Kind: models.EdgeSuccess}},
	}
	run := &models.Run{
		ID: "recovery", McpToken: "fixture-token", Status: models.RunStatusRunning, Graph: graph, StartedAt: time.Now(),
		ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "alice", NodeID: "agent"},
	}
	if interaction == models.InteractionClarify {
		run.FirstMessage = &models.CompositeText{Text: "Original home message"}
	}
	if err := db.Create(run).Error; err != nil {
		t.Fatal(err)
	}
	return db, run, newSessionExecutionFixture()
}

func recoveringEngine(db *gorm.DB, sessions *sessionExecutionFixture) *Engine {
	artifacts := artifact.NewLegacyService(db)
	eng := New(db, mcp.NewHost(artifacts), artifacts, 1, modelconfig.NewSelection(db), nil, nil)
	eng.Sessions = sessions
	eng.SessionRecords = runmodule.NewSessionExecution(db)
	eng.SetAutoRetryMax(1)
	return eng
}

func TestSessionRecoveryDoesNotRedeliverTheOpeningMessage(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionClarify)
	sessions.loseAck = true
	eng := recoveringEngine(db, sessions)
	if err := eng.sessionDriver().Drive(t.Context(), run.ID); err == nil {
		t.Fatal("expected the connection to close after the session accepted the input")
	}
	records := runmodule.NewSessionExecution(db)
	before, visit, err := records.Read(t.Context(), run.ID)
	if err != nil || before.FirstMessageDeliveredAt != nil || before.SessionFlow.Turns[0].TurnID != "" {
		t.Fatalf("outbox before restart: %+v, %v", before.SessionFlow, err)
	}

	if err := recoveringEngine(db, sessions).sessionDriver().Drive(t.Context(), run.ID); err != nil {
		t.Fatal(err)
	}
	after, afterVisit, err := records.Read(t.Context(), run.ID)
	if err != nil || after.Status != models.RunStatusWaitingHuman || after.FirstMessageDeliveredAt == nil || afterVisit.ID != visit.ID {
		t.Fatalf("recovered opening: %s, visit %d, %v", after.Status, afterVisit.ID, err)
	}
	if visit.SandboxReadyAt == nil || afterVisit.SandboxReadyAt == nil || !afterVisit.SandboxReadyAt.Equal(*visit.SandboxReadyAt) {
		t.Fatalf("visit readiness changed after recovery: %v then %v", visit.SandboxReadyAt, afterVisit.SandboxReadyAt)
	}
	if len(sessions.deliveries) != 1 || sessions.deliveries[0].Message.Text != run.FirstMessage.Text || len(sessions.opens) != 1 {
		t.Fatalf("opening was redelivered: %+v", sessions.deliveries)
	}
}

func TestSessionRecoveryAdvancesACommittedResultOnce(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionAuto)
	fault := errors.New("control plane stopped before applying the terminal result")
	sessions.resultHook = func(_ context.Context, result *api.TurnResult) error {
		if result == nil || result.Status != string(models.WorkflowTurnSucceeded) {
			t.Fatal("the result had not committed")
		}
		return fault
	}
	if err := recoveringEngine(db, sessions).sessionDriver().Drive(t.Context(), run.ID); !errors.Is(err, fault) {
		t.Fatalf("interrupted drive: %v", err)
	}
	sessions.resultHook = nil
	after := recoveringEngine(db, sessions)
	driveRecoveredRun(t, after, run.ID)
	driveRecoveredRun(t, after, run.ID)
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusCompleted, []string{"agent", "output"})
	if len(sessions.deliveries) != 1 {
		t.Fatalf("the completed input was delivered %d times", len(sessions.deliveries))
	}
}

func TestSessionAdmissionRequeuesAfterRestartWhenCapacityIsFull(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionAuto)
	run.Graph.FindNode("agent").Config["timeout"] = 1
	run.Status = models.RunStatusQueued
	if err := db.Select("Status", "Graph").Updates(run).Error; err != nil {
		t.Fatal(err)
	}
	sessions.openError = api.ErrSessionCapacity
	restarted := recoveringEngine(db, sessions)
	restarted.SetAutoRetryMax(0)
	runNext := func() {
		t.Helper()
		if !restarted.sem.TryAcquire() {
			t.Fatal("the execution slot is still held")
		}
		id, ok := restarted.claimNextQueued()
		if !ok || id != run.ID {
			t.Fatalf("claimed %q, want %q", id, run.ID)
		}
		restarted.runAdmitted(id)
	}
	runNext()

	saved, visit, err := restarted.SessionRecords.Read(t.Context(), run.ID)
	if err != nil || saved.Status != models.RunStatusQueued || saved.SessionID != "" || visit.ID == 0 || visit.Status != models.NodeRunStatusRunning {
		t.Fatalf("run waiting for capacity: status=%s session=%q visit=%+v err=%v", saved.Status, saved.SessionID, visit, err)
	}
	if saved.SessionFlow.Retries != 0 || len(sessions.deliveries) != 0 {
		t.Fatal("capacity consumed a retry or started a turn")
	}
	if id, ok := restarted.claimNextQueued(); ok {
		t.Fatalf("claimed %q again before the capacity backoff", id)
	}

	// Capacity waits may outlast the node's own execution deadline.
	if err := db.Model(&visit).Update("started_at", time.Now().Add(-2*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	// Another restart clears the scheduler's backoff while retaining B's visit.
	sessions.openError = nil
	restarted = recoveringEngine(db, sessions)
	runNext()
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusCompleted, []string{"agent", "output"})
	if len(sessions.opens) != 2 || len(sessions.deliveries) != 1 || sessions.deliveries[0].StateRunID != visit.ID {
		t.Fatalf("admission restarted the visit or repeated delivery: %+v, %+v", sessions.opens, sessions.deliveries)
	}
}

func TestSessionCancellationWinsAgainstALateCompletion(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionAuto)
	ready, release := make(chan struct{}), make(chan struct{})
	sessions.resultHook = func(ctx context.Context, _ *api.TurnResult) error {
		close(ready)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	eng := recoveringEngine(db, sessions)
	driving := make(chan error, 1)
	go func() { driving <- eng.sessionDriver().Drive(t.Context(), run.ID) }()
	select {
	case <-ready:
	case <-time.After(waitPollTimeout):
		t.Fatal("result query did not arrive")
	}
	err := eng.Cancel(run.ID)
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-driving; err != nil {
		t.Fatal(err)
	}
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusCancelled, []string{"agent"})
	if sessions.closed != 1 {
		t.Fatalf("session close count = %d", sessions.closed)
	}
}

func TestSessionDeliveryRetriesAgainstTheExistingPullRequest(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionAuto)
	// This stands in for the code host reached by both deliveries from the
	// same workspace and source branch. The first attempt loses its reply
	// after creating the PR. The retry performs the existing list-first path.
	var creations int
	var pullRequest string
	sessions.complete = func(turn api.Turn, receipt *api.TurnResult) error {
		if pullRequest == "" {
			pullRequest = "https://example.com/project/pull/17"
			creations++
			receipt.Status, receipt.Completion = string(models.WorkflowTurnStopped), nil
			return nil
		}
		if !strings.Contains(turn.Message.Text, "find and reuse the pull request") {
			return errors.New("delivery recovery omitted the existing PR check")
		}
		receipt.Completion = []byte(`{"status":"success","handoff":"delivered","outputs":{"mr_url":"` + pullRequest + `"}}`)
		return nil
	}
	fault := errors.New("platform restarted before recording the delivery result")
	sessions.resultHook = func(context.Context, *api.TurnResult) error { return fault }
	if err := recoveringEngine(db, sessions).sessionDriver().Drive(t.Context(), run.ID); !errors.Is(err, fault) {
		t.Fatalf("initial delivery interruption: %v", err)
	}
	sessions.resultHook = nil
	driveRecoveredRun(t, recoveringEngine(db, sessions), run.ID)
	assertRecoveredSessionNodes(t, db, run.ID, models.RunStatusCompleted, []string{"agent", "output"})
	if creations != 1 || len(sessions.deliveries) != 2 || len(sessions.opens) != 1 {
		t.Fatalf("created %d PRs from %d turns in %d sessions", creations, len(sessions.deliveries), len(sessions.opens))
	}
}

func TestSessionDeadlineSurvivesRestartAndCanBeRetried(t *testing.T) {
	db, run, sessions := sessionRecoveryFixture(t, models.InteractionAuto)
	agent := run.Graph.FindNode("agent")
	agent.Config["timeout"] = 1
	started := time.Now().Add(-2 * time.Minute)
	visit := models.StateRun{
		RunID: run.ID, NodeID: "agent", NodeType: models.NodeTypeAgent, Iteration: 1,
		Status: models.NodeRunStatusRunning, StartedAt: &started,
	}
	if err := db.Create(&visit).Error; err != nil {
		t.Fatal(err)
	}
	run.SessionID, run.SessionFlow.VisitID = sessions.ID(), visit.ID
	run.SessionFlow.AgentReady = true
	run.SessionFlow.Turns = []models.RunSessionTurn{{RequestID: "work", TurnID: "turn:work", Kind: models.RunSessionTurnAutomatic}}
	sessions.receipts["turn:work"] = &api.TurnResult{
		Scope:  api.TurnScope{RunID: run.ID, StateRunID: visit.ID, NodeID: visit.NodeID, TurnID: "turn:work"},
		Status: string(models.WorkflowTurnRunning), StartedAt: started,
	}
	if err := db.Select("Graph", "SessionID", "SessionFlow").Updates(run).Error; err != nil {
		t.Fatal(err)
	}
	resumed := recoveringEngine(db, sessions)
	driveRecoveredRun(t, resumed, run.ID)
	if err := db.Take(&visit, visit.ID).Error; err != nil || visit.Status != models.NodeRunStatusFailed || visit.Error == "" {
		t.Fatalf("expired visit: %+v, %v", visit, err)
	}
	if len(sessions.deliveries) != 0 {
		t.Fatal("an expired visit delivered a new turn")
	}
	if err := resumed.ResumeFrom(run.ID, ""); err != nil {
		t.Fatal(err)
	}
	status, _, err := runmodule.NewSessionExecution(db).Read(t.Context(), run.ID)
	if err != nil || status.Status != models.RunStatusQueued || !status.SessionFlow.Reopen || status.SessionFlow.VisitID != 0 {
		t.Fatalf("retry did not retain the session and select a fresh visit: %+v, %v", status.SessionFlow, err)
	}
}

func driveRecoveredRun(t *testing.T, e *Engine, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), waitPollTimeout)
	defer cancel()
	if err := e.sessionDriver().Drive(ctx, id); err != nil {
		t.Fatal(err)
	}
}

func assertRecoveredSessionNodes(t *testing.T, db *gorm.DB, id string, want models.RunStatus, nodes []string) {
	t.Helper()
	var run models.Run
	if err := db.Take(&run, "id = ?", id).Error; err != nil || run.Status != want {
		t.Fatalf("terminal state = %s, %v, want %s", run.Status, err, want)
	}
	var visits []models.StateRun
	if err := db.Where("run_id = ?", id).Order("id").Find(&visits).Error; err != nil {
		t.Fatal(err)
	}
	if len(visits) != len(nodes) {
		t.Fatalf("visits = %+v, want %v", visits, nodes)
	}
	for i, v := range visits {
		if v.NodeID != nodes[i] || v.Iteration != 1 {
			t.Fatalf("unexpected visit %d: %+v", i, v)
		}
	}
}
