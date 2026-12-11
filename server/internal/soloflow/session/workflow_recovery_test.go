package session

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxops"
	flowapi "github.com/cocofhu/grasp/internal/soloflow/api"
)

func TestWorkflowRecoveryReattachesClaimedTurnWithoutRepeatingIt(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 2)
	row := openReadyWorkflow(t, old, "workflow-live-recovery")
	const active, next = "original-request", "queued-request"
	acceptWorkflowReceipt(t, old, row, active)
	acceptWorkflowReceipt(t, old, row, next)
	claimed, err := old.workflowTurns.Start(t.Context(), row.ID, active)
	if err != nil || !claimed {
		t.Fatalf("claim original operation: %t, %v", claimed, err)
	}
	if err := db.Create(&models.SoloMessage{
		ID: active, SessionID: row.ID, Role: models.SoloMessageRoleUser, Content: active,
	}).Error; err != nil {
		t.Fatal(err)
	}
	restarted := NewSoloService(db, old.sbx, old.agents, old.projects)
	chat := &recoveryChat{gateChat: newGateChat(false), attached: make(chan models.WorkflowTurnScope, 2)}
	restarted.SetChatterForTest(chat)
	restarted.RestoreQueuedTurns()
	restarted.RestoreQueuedTurns()
	receipt := waitForWorkflowStatus(t, restarted, row.ID, active, models.WorkflowTurnSucceeded)
	waitForWorkflowStatus(t, restarted, row.ID, next, models.WorkflowTurnSucceeded)
	select {
	case scope := <-chat.attached:
		if scope != receipt.Scope() || scope.RunID != *row.RunID || scope.StateRunID != 1 {
			t.Fatalf("reattachment scope: %+v", scope)
		}
	default:
		t.Fatal("worker did not reattach to the original operation")
	}
	if len(chat.attached) != 0 || receipt.Result == nil || receipt.Result.Text != "recovered reply" || receipt.Result.Usage == nil || receipt.Result.Usage.OutputTokens != 9 {
		t.Fatalf("recovered result: %+v", receipt.Result)
	}
	if got := chat.snapshot(); len(got) != 1 || got[0] != next {
		t.Fatalf("recovery submitted %v, want only the previously queued message", got)
	}
}

type recoveryChat struct {
	*gateChat
	attached chan models.WorkflowTurnScope
}

func (c *recoveryChat) RecoverWorkflowTurn(ctx context.Context, _ uint, _ *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	c.attached <- models.WorkflowTurnScopeFromContext(ctx)
	onEvent(json.RawMessage(`{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"recovered reply"}}}`))
	return &models.TokenUsage{OutputTokens: 9}, nil, nil
}

func TestWorkflowSessionCanRetryAdmissionWithTheSameOwner(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, _, db := newSoloFixture(t, port, 1)
	occupied := models.Sandbox{Name: "occupied", Status: models.SandboxStatusRunning, Purpose: models.SandboxPurposeSolo}
	if err := db.Create(&occupied).Error; err != nil {
		t.Fatal(err)
	}
	run := models.Run{ID: "workflow-limited", McpToken: "token-limited", Status: models.RunStatusRunning}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	spec := flowapi.WorkflowOpen{RunID: run.ID, UserID: "alice", AgentName: "agentA"}
	var limit sandboxops.ErrSandboxLimit
	if _, err := solo.OpenWorkflow(t.Context(), spec); !errors.As(err, &limit) {
		t.Fatalf("expected capacity rejection: %v", err)
	}
	reserved, err := solo.WorkflowSession(t.Context(), run.ID)
	if err != nil || reserved == nil || reserved.SandboxID != 0 {
		t.Fatalf("session after capacity rejection: %+v, %v", reserved, err)
	}
	if err := db.Delete(&occupied).Error; err != nil {
		t.Fatal(err)
	}
	otherOwner := spec
	otherOwner.UserID = "bob"
	if _, err := solo.OpenWorkflow(t.Context(), otherOwner); err == nil {
		t.Fatal("another user claimed the reserved session")
	}
	id, err := solo.OpenWorkflow(t.Context(), spec)
	if err != nil || id != reserved.ID {
		t.Fatalf("admission retry: %q, %v, want %q", id, err, reserved.ID)
	}
	waitFor(t, "workflow resident ready after retry", func() bool {
		row, err := solo.Load(id)
		return err == nil && row.Status == models.SoloStatusRunning
	})
}

func TestWorkflowSessionReattachesResidentAfterLostBinding(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, old, "workflow-lost-binding")
	// The resident made it to readiness, but the process died before recording its ID.
	if err := db.Model(&models.SoloSession{ID: row.ID}).Updates(map[string]any{
		"sandbox_id": 0, "status": models.SoloStatusStarting,
	}).Error; err != nil {
		t.Fatal(err)
	}

	restarted := NewSoloService(db, old.sbx, old.agents, old.projects)
	id, err := restarted.OpenWorkflow(t.Context(), flowapi.WorkflowOpen{
		RunID: *row.RunID, UserID: row.UserID, AgentName: row.AgentName,
	})
	if err != nil || id != row.ID {
		t.Fatalf("reopen lost binding: %q, %v", id, err)
	}
	rebound, err := restarted.Load(id)
	if err != nil || rebound.SandboxID != row.SandboxID || rebound.Status != models.SoloStatusRunning {
		t.Fatalf("rebound session: %+v, %v", rebound, err)
	}
	var count int64
	if err := db.Model(&models.Sandbox{}).Where("run_id = ?", *row.RunID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("workflow resident count = %d, %v", count, err)
	}
}

func TestWorkflowSessionRestoresDeferredQueueOnceAfterResume(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, old, "workflow-stopped")
	old.CompleteStop(row.ID)
	acceptWorkflowReceipt(t, old, row, "waiting-for-resume")

	restarted := NewSoloService(db, old.sbx, old.agents, old.projects)
	gate := newGateChat(false)
	restarted.SetChatterForTest(gate)
	restarted.RestoreQueuedTurns()
	if !restarted.runtime.Deferred(row.ID) || restarted.lookup(row.ID) != nil {
		t.Fatal("the stopped session started delivering its saved queue")
	}
	waitForWorkflowStatus(t, restarted, row.ID, "waiting-for-resume", models.WorkflowTurnQueued)

	// The resident owner signals readiness after restoring a stopped workspace.
	if marked, err := restarted.MarkSoloStarting(row.ID, time.Now()); err != nil || !marked {
		t.Fatalf("mark resuming: %t, %v", marked, err)
	}
	restarted.onSandboxRecovered(row.SandboxID)
	waitForWorkflowStatus(t, restarted, row.ID, "waiting-for-resume", models.WorkflowTurnSucceeded)
	restarted.onSandboxRecovered(row.SandboxID)
	restarted.RestoreQueuedTurns()
	if restarted.runtime.Deferred(row.ID) {
		t.Fatal("the resumed queue is still blocked by a deferred restore")
	}
	if got := gate.snapshot(); len(got) != 1 || got[0] != "waiting-for-resume" {
		t.Fatalf("delivered inputs: %q", got)
	}
}

func TestWorkflowMessageWakesTheIdleResident(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, residents, gateway, db := newSoloFixture(t, port, 3)
	chat := newGateChat(false)
	solo.SetChatterForTest(chat)
	row := openReadyWorkflow(t, solo, "workflow-idle-wake")
	box, err := residents.Get(row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	gateway.SetStatus(box.Name, "stopped")
	input := workflowMessage(row, "after-idle-pause")
	turn := submitWorkflowTestTurn(t, solo, row.ID, input)
	saved := waitForWorkflowStatus(t, solo, row.ID, turn, models.WorkflowTurnSucceeded)
	if saved.Scope().StateRunID != input.StateRunID || chat.count() != 1 {
		t.Fatalf("recovered receipt: %+v, deliveries: %d", saved.Scope(), chat.count())
	}
	if state := residents.Manager().Status(t.Context(), box.Name); state != "running" {
		t.Fatalf("original resident did not wake: %s", state)
	}
	var count int64
	if err := db.Model(&models.Sandbox{}).Where("run_id = ?", *row.RunID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("resident count after wake: %d, %v", count, err)
	}
}

func TestWorkflowSessionCancelsDeferredQueueWithoutDeliveringIt(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, old, "workflow-cancel-stopped")
	old.CompleteStop(row.ID)
	acceptWorkflowReceipt(t, old, row, "pending-at-cancel")

	restarted := NewSoloService(db, old.sbx, old.agents, old.projects)
	gate := newGateChat(false)
	restarted.SetChatterForTest(gate)
	restarted.RestoreQueuedTurns()
	if err := restarted.CancelWorkflow(t.Context(), row.ID); err != nil {
		t.Fatal(err)
	}
	waitForWorkflowStatus(t, restarted, row.ID, "pending-at-cancel", models.WorkflowTurnStopped)
	restarted.RestoreQueuedTurns()
	if restarted.runtime.Deferred(row.ID) || restarted.lookup(row.ID) != nil || gate.count() != 0 {
		t.Fatal("cancelled saved input entered the live queue")
	}
}

func TestWorkflowSessionDoesNotReplayClaimedOrMisScopedInputs(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, old, "workflow-stored-failure")
	turnID := "failed-before-restart"
	acceptWorkflowReceipt(t, old, row, turnID)
	misScoped := "payload-from-another-visit"
	acceptWorkflowReceipt(t, old, row, misScoped)
	if err := db.Model(&models.WorkflowTurn{ID: misScoped}).Update("state_run_id", 2).Error; err != nil {
		t.Fatal(err)
	}
	if started, err := old.workflowTurns.Start(t.Context(), row.ID, turnID); err != nil || !started {
		t.Fatalf("claim Agent input: %t, %v", started, err)
	}
	reply := models.SoloMessage{
		ID: "reply:" + turnID, SessionID: row.ID, TurnID: turnID, Role: models.SoloMessageRoleAssistant,
		Content: "partial output", Status: models.SoloMessageStatusFailed, Error: "Agent connection closed",
	}
	if err := db.Create(&reply).Error; err != nil {
		t.Fatal(err)
	}

	restarted := NewSoloService(db, old.sbx, old.agents, old.projects)
	gate := newGateChat(false)
	restarted.SetChatterForTest(gate)
	restarted.RestoreQueuedTurns()
	recovered := waitForWorkflowStatus(t, restarted, row.ID, turnID, models.WorkflowTurnFailed)
	if recovered.Result == nil || recovered.Result.Text != reply.Content || recovered.Result.Error != reply.Error {
		t.Fatalf("recovered failure: %+v", recovered.Result)
	}
	waitForWorkflowStatus(t, restarted, row.ID, misScoped, models.WorkflowTurnStopped)
	if restarted.lookup(row.ID) != nil || gate.count() != 0 {
		t.Fatal("a claimed or mis-scoped input reached the Agent")
	}
}

func openReadyWorkflow(t *testing.T, solo *SoloService, runID string) models.SoloSession {
	t.Helper()
	run := models.Run{ID: runID, McpToken: "token-" + runID, Status: models.RunStatusRunning}
	if err := solo.db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	id, err := solo.OpenWorkflow(t.Context(), flowapi.WorkflowOpen{RunID: runID, UserID: "alice", AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	var row *models.SoloSession
	waitFor(t, "workflow resident ready", func() bool {
		row, err = solo.Load(id)
		return err == nil && row.Status == models.SoloStatusRunning
	})
	return *row
}

func acceptWorkflowReceipt(t *testing.T, solo *SoloService, row models.SoloSession, turnID string) {
	t.Helper()
	scope := models.WorkflowTurnScope{RunID: *row.RunID, StateRunID: 1, NodeID: "clarify", TurnID: turnID}
	payload, err := json.Marshal(soloTurn{ID: turnID, Text: turnID, Workflow: &scope})
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := solo.workflowTurns.Accept(t.Context(), chatsession.WorkflowReceipt{
		ID: turnID, SessionID: row.ID, RunID: scope.RunID, StateRunID: scope.StateRunID, NodeID: scope.NodeID, Payload: payload,
	})
	if err != nil || !accepted {
		t.Fatalf("save queued receipt %q: %t, %v", turnID, accepted, err)
	}
}
