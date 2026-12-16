package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/chatsession"
	engineapi "github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	runmodule "github.com/cocofhu/grasp/internal/run"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/soloflow"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestWorkflowSessionResultQueriesExactArtifactVersions(t *testing.T) {
	db := persistenceDB(t)
	if err := db.AutoMigrate(&models.WorkflowTurn{}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	runID := "workflow-review"
	sessionID := "workflow-session"
	if err := db.Create(&models.SoloSession{ID: sessionID, RunID: &runID, UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	arts := artifact.NewLegacyService(db)
	turns := newReviewTurns(t, db, runID, sessionID)
	writer := &workflowArtifactWriter{Service: artifact.APIOf(arts), active: turns.ActiveScope, expect: turns.ExpectCompletion, sessions: solo.NewRecords(db)}
	host := workflowMCP{Host: mcp.NewHost(mcp.NewArtifactStore(writer))}
	writer.host = host.Host
	host.AddScopeSource(func(id string) (string, bool, bool) { return "review-token", id == runID, id == runID })
	port := workflowSessions{solo: solosession.NewSoloService(db, nil, nil, nil), artifacts: arts}
	session, err := port.Get(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}

	starts := make(map[string]time.Time)
	for i, id := range []string{"first-review", "second-review"} {
		startReviewReceipt(t, turns, chatsession.WorkflowReceipt{
			ID: id, SessionID: sessionID, RunID: runID, StateRunID: uint(i + 1), NodeID: "review",
		})
		running, err := session.Result(ctx, id)
		if err != nil || running == nil || running.StartedAt.IsZero() || !running.SettledAt.IsZero() {
			t.Fatalf("missing worker claim: %+v, %v", running, err)
		}
		starts[id] = running.StartedAt
		host.BeginWorkflowTurn(runID, "review", nil, "", false)
		if i == 0 {
			if _, err := writer.Save(ctx, runID, "review", "test_result.json", "json", `{"passed":1}`); err != nil {
				t.Fatal(err)
			}
		}
		// Content-identical signals in different visits still have separate provenance.
		finishReviewThroughMCP(t, host.Host, writer, runID)
		if err := turns.Settle(ctx, sessionID, id, models.WorkflowTurnSucceeded, models.WorkflowTurnResult{
			Usage: &models.TokenUsage{OutputTokens: 3},
		}); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range []string{"first-review", "second-review"} {
		assertReviewResult(t, session, runID, id, i+1, 2-i)
		receipt, err := turns.Find(ctx, sessionID, id)
		if err != nil || receipt == nil || receipt.UpdatedAt.IsZero() {
			t.Fatalf("missing persisted timestamp: %v", err)
		}
		result, err := session.Result(ctx, id)
		if err != nil || result == nil || !result.SettledAt.Equal(receipt.UpdatedAt) {
			t.Fatalf("lost terminal timestamp: %v", err)
		}
		if !result.StartedAt.Equal(starts[id]) || result.SettledAt.Before(result.StartedAt) {
			t.Fatalf("worker interval changed on settlement: %v, %+v", starts[id], result)
		}
	}
	if _, err := writer.Save(ctx, runID, "review", "test_result.json", "json", "{}"); err == nil {
		t.Fatal("a later write without an active receipt was accepted")
	}
}

func TestWorkflowCompletionToolFollowsThePersistedConfirmPermission(t *testing.T) {
	db := persistenceDB(t)
	if err := db.AutoMigrate(&models.WorkflowTurn{}); err != nil {
		t.Fatal(err)
	}
	runID := "workflow-confirm"
	const sessionID = "workflow-session"
	if err := db.Create(&models.SoloSession{ID: sessionID, RunID: &runID, UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	artifacts := artifact.NewLegacyService(db)
	receipts := newReviewTurns(t, db, runID, sessionID)
	rows := solo.NewRecords(db)
	writer := &workflowArtifactWriter{Service: artifact.APIOf(artifacts), active: receipts.ActiveScope, expect: receipts.ExpectCompletion, sessions: rows}
	host := mcp.NewHost(mcp.NewArtifactStore(writer))
	writer.host = host
	host.AddScopeSource(func(id string) (string, bool, bool) { return "review-token", id == runID, id == runID })
	tools := workflowMCP{Host: host, completion: soloflow.WorkflowCompletionPermission(db), sessions: rows}
	host.SetOutcomePermissionSource(tools.OutcomePermission)
	host.SetActiveNode(runID, "review", &models.AgentCapabilities{Interaction: models.InteractionClarify}, "")

	normal := chatsession.WorkflowReceipt{
		ID: "clarify-prompt", SessionID: sessionID, RunID: runID, StateRunID: 1, NodeID: "review", Payload: []byte(`{}`),
	}
	startReviewReceipt(t, receipts, normal)
	host.SetOutcomeAllowed(runID, true)
	assertWorkflowCompletionListed(t, host, runID, false)
	if err := receipts.Settle(t.Context(), sessionID, normal.ID, models.WorkflowTurnSucceeded, models.WorkflowTurnResult{}); err != nil {
		t.Fatal(err)
	}
	confirmation := normal
	confirmation.ID = "clarify-confirm"
	confirmation.Payload = []byte(`{"AllowCompletion":true}`)
	startReviewReceipt(t, receipts, confirmation)
	host.SetOutcomeAllowed(runID, false)
	assertWorkflowCompletionListed(t, host, runID, true)
	finishReviewThroughMCP(t, host, writer, runID)
	if err := receipts.Settle(t.Context(), sessionID, confirmation.ID, models.WorkflowTurnSucceeded, models.WorkflowTurnResult{}); err != nil {
		t.Fatal(err)
	}
	host.SetOutcomeAllowed(runID, true)
	assertWorkflowCompletionListed(t, host, runID, false)
}

func assertWorkflowCompletionListed(t *testing.T, host *mcp.Host, runID string, want bool) {
	t.Helper()
	status, response := host.ServeRPC(runID, "review-token", []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if got := strings.Contains(string(response), `"name":"node_complete"`); status != 200 || got != want {
		t.Fatalf("tools/list HTTP %d, node_complete = %t, want %t", status, got, want)
	}
}

func finishReviewThroughMCP(t *testing.T, host *mcp.Host, writer *workflowArtifactWriter, runID string) {
	t.Helper()
	mark := mcp.OutcomeJSON(mcp.NodeOutcome{Status: mcp.OutcomeSuccess})
	if _, err := writer.Save(t.Context(), runID, "review", mcp.NodeOutcomeArtifactName, "json", mark); err == nil {
		t.Fatal("a write without a completion signal was accepted")
	}
	message := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"node_complete","arguments":{"status":"success"}}}`)
	status, payload := host.ServeRPC(runID, "review-token", message)
	var response struct {
		Error  json.RawMessage
		Result struct{ IsError bool }
	}
	if err := json.Unmarshal(payload, &response); status != 200 || err != nil || len(response.Error) != 0 || response.Result.IsError {
		t.Fatalf("node_complete: status=%d payload=%s err=%v", status, payload, err)
	}
}

func TestWorkflowRejectsUnpersistedCompletion(t *testing.T) {
	for _, tc := range []struct {
		name            string
		previous, retry bool
	}{{"first", false, false}, {"correction", true, false}, {"replacement", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			checkRejectedWorkflowCompletion(t, tc.previous, tc.retry)
		})
	}
}

func checkRejectedWorkflowCompletion(t *testing.T, previous, retry bool) {
	t.Helper()
	db := persistenceDB(t)
	if err := db.AutoMigrate(&models.WorkflowTurn{}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	runID := "workflow-correct"
	if err := db.Create(&models.SoloSession{ID: "sess", RunID: &runID, UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	turns := newReviewTurns(t, db, runID, "sess")
	arts := artifact.NewLegacyService(db)
	writer := &workflowArtifactWriter{Service: artifact.APIOf(arts), active: turns.ActiveScope, expect: turns.ExpectCompletion, sessions: solo.NewRecords(db)}
	host := workflowMCP{Host: mcp.NewHost(mcp.NewArtifactStore(writer))}
	writer.host = host.Host
	host.AddScopeSource(func(id string) (string, bool, bool) { return "review-token", id == runID, id == runID })
	startReviewReceipt(t, turns, chatsession.WorkflowReceipt{ID: "review-turn", SessionID: "sess", RunID: runID, StateRunID: 1, NodeID: "review"})
	host.BeginWorkflowTurn(runID, "review", nil, "", true)
	action := "INSERT"
	if previous {
		finishReviewThroughMCP(t, host.Host, writer, runID)
		action = "UPDATE"
	}
	if err := db.Exec("CREATE TRIGGER reject_completion BEFORE " + action + " ON artifacts WHEN NEW.name = 'node_complete.json' BEGIN SELECT RAISE(ABORT, 'write rejected'); END").Error; err != nil {
		t.Fatal(err)
	}
	callFailedCompletion(t, host.Host, runID, true)
	if _, ok := host.PeekOutcome(runID, "review"); ok {
		t.Fatal("failed write left an in-memory completion")
	}
	if retry {
		if err := db.Exec("DROP TRIGGER reject_completion").Error; err != nil {
			t.Fatal(err)
		}
		callFailedCompletion(t, host.Host, runID, false)
	}
	if err := turns.Settle(ctx, "sess", "review-turn", models.WorkflowTurnSucceeded, models.WorkflowTurnResult{}); err != nil {
		t.Fatal(err)
	}
	port := workflowSessions{solo: solosession.NewSoloService(db, nil, nil, nil), artifacts: arts}
	session, err := port.Get(ctx, "sess")
	if err != nil {
		t.Fatal(err)
	}
	got, err := session.Result(ctx, "review-turn")
	if err != nil {
		t.Fatal(err)
	}
	if !retry && len(got.Completion) != 0 || retry && !strings.Contains(string(got.Completion), "offline") {
		t.Fatalf("wrong durable completion: %s", got.Completion)
	}
}

func callFailedCompletion(t *testing.T, host *mcp.Host, runID string, wantError bool) {
	t.Helper()
	status, payload := host.ServeRPC(runID, "review-token", []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"node_complete","arguments":{"status":"failed","error":"review machine offline"}}}`))
	var response struct{ Result struct{ IsError bool } }
	if status != 200 || json.Unmarshal(payload, &response) != nil || response.Result.IsError != wantError {
		t.Fatalf("response=%s status=%d wantError=%t", payload, status, wantError)
	}
}

func newReviewTurns(t *testing.T, db *gorm.DB, runID, sessionID string) *chatsession.WorkflowTurns {
	t.Helper()
	run := models.Run{ID: runID, SessionID: sessionID, ExecutionVersion: models.RunExecutionSession, Status: models.RunStatusRunning, SessionFlow: &models.RunSessionFlow{Owner: "alice"}}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	return chatsession.NewWorkflowTurns(db).WithRunFilter(runmodule.DispatchableRuns)
}

func startReviewReceipt(t *testing.T, turns *chatsession.WorkflowTurns, receipt chatsession.WorkflowReceipt) {
	t.Helper()
	added, err := turns.Accept(t.Context(), receipt)
	if err != nil || !added {
		t.Fatalf("accept %s: %t %v", receipt.ID, added, err)
	}
	claimed, err := turns.Start(t.Context(), receipt.SessionID, receipt.ID)
	if err != nil || !claimed {
		t.Fatalf("claim %s: %t %v", receipt.ID, claimed, err)
	}
}

func assertReviewResult(t *testing.T, session engineapi.Session, runID, id string, visit, artifactCount int) {
	t.Helper()
	result, err := session.Result(t.Context(), id)
	if err != nil || result == nil {
		t.Fatalf("lookup %s: %+v %v", id, result, err)
	}
	want := engineapi.TurnScope{RunID: runID, NodeID: "review", StateRunID: uint(visit), TurnID: id}
	if result.Scope != want || result.Status != string(models.WorkflowTurnSucceeded) {
		t.Fatalf("incomplete receipt: %+v", result)
	}
	if result.Reply == nil || result.Reply.Usage == nil || result.Reply.Usage.OutputTokens != 3 {
		t.Fatalf("stored usage: %+v", result.Reply)
	}
	var mark mcp.NodeOutcome
	if len(result.Artifacts) != artifactCount || json.Unmarshal(result.Completion, &mark) != nil || mark.Status != mcp.OutcomeSuccess {
		t.Fatalf("unexpected revisions (%s): %+v", id, result.Artifacts)
	}
	for _, version := range result.Artifacts {
		if version.Name == mcp.NodeOutcomeArtifactName && version.Revision != visit {
			t.Fatalf("wrong completion version for %s: %+v", id, version)
		}
	}
}

func TestWorkflowRecoveredReplyEndsBudgetAtSave(t *testing.T) {
	db := persistenceDB(t)
	if err := db.AutoMigrate(&models.WorkflowTurn{}, &models.ChatPendingTurn{}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	const sessionID = "interrupted-session"
	runID := "interrupted-run"
	if err := db.Create(&models.SoloSession{ID: sessionID, RunID: &runID, UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	turns := newReviewTurns(t, db, runID, sessionID)
	const id = "saved"
	startReviewReceipt(t, turns, chatsession.WorkflowReceipt{ID: id, SessionID: sessionID, RunID: runID, StateRunID: 1, NodeID: "agent"})
	start := time.Now().UTC().Truncate(time.Second).Add(-120 * time.Second)
	if err := db.Model(&models.WorkflowTurn{ID: id}).UpdateColumn("updated_at", start).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.SoloMessage{ID: "reply:" + id, TurnID: id, SessionID: sessionID, Role: models.SoloMessageRoleAssistant, Status: models.SoloMessageStatusOK, CreatedAt: start.Add(10 * time.Second), Content: "done"}).Error; err != nil {
		t.Fatal(err)
	}
	// Bootstrap only after the previous worker's durable writes exist.
	svc := solosession.NewSoloService(db, nil, nil, nil)
	svc.SetChatterForTest(struct{ solosession.SoloResidents }{})
	port := workflowSessions{solo: svc, artifacts: artifact.NewLegacyService(db)}
	session, err := port.Get(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	svc.RestoreQueuedTurns()
	result, err := session.Result(ctx, id)
	if err != nil || result == nil || result.Status != string(models.WorkflowTurnSucceeded) || !result.StartedAt.Equal(start) || result.SettledAt.Sub(start) != 10*time.Second {
		t.Fatalf("expected 10s execution despite 120s recovery: %+v %v", result, err)
	}
}

func TestWorkflowReviewReadFailurePreservesFailedMark(t *testing.T) {

	db := persistenceDB(t)
	if err := db.AutoMigrate(&models.WorkflowTurn{}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	runID := "workflow-correct"
	if err := db.Create(&models.SoloSession{ID: "sess", RunID: &runID, UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	turns := newReviewTurns(t, db, runID, "sess")
	arts := artifact.NewLegacyService(db)
	writer := &workflowArtifactWriter{Service: artifact.APIOf(arts), active: turns.ActiveScope, expect: turns.ExpectCompletion, sessions: solo.NewRecords(db)}
	host := workflowMCP{Host: mcp.NewHost(mcp.NewArtifactStore(writer))}
	writer.host = host.Host
	host.AddScopeSource(func(id string) (string, bool, bool) { return "review-token", id == runID, id == runID })
	startReviewReceipt(t, turns, chatsession.WorkflowReceipt{ID: "review-turn", SessionID: "sess", RunID: runID, StateRunID: 1, NodeID: "review"})
	host.BeginWorkflowTurn(runID, "review", nil, "", true)
	callFailedCompletion(t, host.Host, runID, false)
	if err := turns.Settle(ctx, "sess", "review-turn", models.WorkflowTurnSucceeded, models.WorkflowTurnResult{}); err != nil {
		t.Fatal(err)
	}
	port := workflowSessions{solo: solosession.NewSoloService(db, nil, nil, nil), artifacts: arts}
	session, err := port.Get(ctx, "sess")
	if err != nil {
		t.Fatal(err)
	}

	fault := errors.New("transient read failure")
	injected := false
	if err := db.Callback().Query().Before("gorm:query").Register("fail-mark-read", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*models.Artifact); ok && !injected {
			injected = true
			_ = tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if result, err := session.Result(ctx, "review-turn"); result != nil || !errors.Is(err, fault) {
		t.Fatalf("unexpected result on storage error: %+v %v", result, err)
	}
	next, err := session.Result(ctx, "review-turn")
	if err != nil || next == nil || !strings.Contains(string(next.Completion), "offline") {
		t.Fatalf("lost original failure: %+v %v", next, err)
	}
}

func TestWorkflowEngineWritesRunErrorAfterSettlement(t *testing.T) {
	db := persistenceDB(t)
	if err := db.AutoMigrate(&models.WorkflowTurn{}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	runID := "workflow-review"
	sessionID := "workflow-session"
	if err := db.Create(&models.SoloSession{ID: sessionID, RunID: &runID, UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	arts := artifact.NewLegacyService(db)
	turns := newReviewTurns(t, db, runID, sessionID)
	writer := &workflowArtifactWriter{Service: artifact.APIOf(arts), active: turns.ActiveScope, expect: turns.ExpectCompletion, sessions: solo.NewRecords(db)}
	agentStore, engineStore := writer.stores()
	startReviewReceipt(t, turns, chatsession.WorkflowReceipt{ID: "failed", SessionID: sessionID, RunID: runID, StateRunID: 1, NodeID: "review"})
	if err := turns.Settle(ctx, sessionID, "failed", models.WorkflowTurnFailed, models.WorkflowTurnResult{}); err != nil {
		t.Fatal(err)
	}
	const body = `{"error":"review failed"}`
	if _, err := agentStore.Save(runID, "review", runmodule.RunErrorArtifactName, "json", body); err == nil {
		t.Fatal("accepted late Agent write")
	}
	if _, err := engineStore.Save(runID, "review", runmodule.RunErrorArtifactName, "json", body); err != nil {
		t.Fatal(err)
	}
	if content, found := arts.Get(runID, runmodule.RunErrorArtifactName); !found || content != body {
		t.Fatalf("missing run error after settlement: %q", content)
	}
}
