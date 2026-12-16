package session

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	flowapi "github.com/cocofhu/grasp/internal/soloflow/api"
)

func TestWorkflowSessionOpensOnceAndRemembersDeliveredRequests(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, gateway, db := newSoloFixture(t, port, 4)
	gate := newGateChat(true)
	solo.SetChatterForTest(gate)
	t.Cleanup(gate.release)
	run := models.Run{
		ID: "workflow-run", McpToken: "workflow-token", Status: models.RunStatusRunning, ExecutionVersion: models.RunExecutionSession,
		SandboxEnv: []models.EnvEntry{{Key: "AGENT_FLAG", Value: "frozen-run-value"}},
	}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}

	spec := flowapi.WorkflowOpen{RunID: run.ID, UserID: "alice", AgentName: "agentA"}
	var ids [4]string
	var openers sync.WaitGroup
	for i := range ids {
		openers.Go(func() {
			id, err := solo.OpenWorkflow(t.Context(), spec)
			if err != nil {
				t.Error(err)
			}
			ids[i] = id
		})
	}
	openers.Wait()
	id := ids[0]
	for _, other := range ids {
		if id == "" || other != id {
			t.Fatalf("openers received different sessions: %v", ids)
		}
	}
	var boxes []models.Sandbox
	if err := db.Where("run_id = ?", run.ID).Find(&boxes).Error; err != nil || len(boxes) != 1 || boxes[0].ThreadID != id {
		t.Fatalf("workflow resident reservation: %d rows, %v", len(boxes), err)
	}

	bindWorkflowRun(t, solo, run.ID, id)
	input := flowapi.WorkflowInput{
		RunID: run.ID, StateRunID: 1, NodeID: "clarify", RequestID: "opening-message",
		Message: models.CompositeText{Text: "start once"},
	}
	turn := submitWorkflowTestTurn(t, solo, id, input)
	waitFor(t, "Agent received workflow input", gate.started)
	if env := gateway.LastCreateEnv()["AGENT_FLAG"]; env != "frozen-run-value" {
		t.Fatalf("resident env did not use the saved run inputs: %q", env)
	}
	if retry := submitWorkflowTestTurn(t, solo, id, input); retry != turn {
		t.Fatalf("retry returned %q, want %q", retry, turn)
	}
	if err := solo.UseWorkflowAgent(t.Context(), id, "agentB", "en"); err == nil {
		t.Fatal("Agent changed while a workflow turn was running")
	}
	otherVisit := input
	otherVisit.StateRunID++
	otherVisit.RequestID = "another-visit"
	if _, err := solo.SubmitWorkflow(t.Context(), id, otherVisit); err == nil {
		t.Fatal("next visit entered the busy workflow queue")
	}
	if _, err := solo.SubmitWorkflow(t.Context(), id, flowapi.WorkflowInput{
		RunID: run.ID, StateRunID: 2, NodeID: "clarify", RequestID: input.RequestID, Message: input.Message,
	}); err == nil {
		t.Fatal("a reused request id changed visits")
	}

	queued := input
	const clientID = "a4697f43-bf2f-4bb6-bcd2-b5068f424647"
	queued.RequestID = models.WorkflowReplyRequest(queued.StateRunID, clientID)
	discarded := submitWorkflowTestTurn(t, solo, id, queued)
	snapshot := solo.findQueue(id).Snapshot()
	if len(snapshot.Items) != 1 || snapshot.Items[0]["clientMessageId"] != clientID || snapshot.Items[0]["id"] != discarded {
		t.Fatalf("workflow queue did not echo the accepted reply: %+v", snapshot.Items)
	}
	if err := solo.RemoveQueued(id, "alice", discarded); err != nil {
		t.Fatal(err)
	}
	if retry := submitWorkflowTestTurn(t, solo, id, queued); retry != discarded {
		t.Fatalf("discarded request returned a new id: %q", retry)
	}
	waitForWorkflowStatus(t, solo, id, discarded, models.WorkflowTurnStopped)

	gate.release()
	result := waitForWorkflowStatus(t, solo, id, turn, models.WorkflowTurnSucceeded)
	if result.Result == nil || result.Result.Usage == nil || result.Scope().StateRunID != 1 {
		t.Fatalf("terminal receipt lost its scope or usage: %+v", result)
	}
	if retry := submitWorkflowTestTurn(t, solo, id, input); retry != turn || gate.count() != 1 {
		t.Fatalf("finished request re-entered the FIFO: id=%q prompts=%d", retry, gate.count())
	}
}

func TestWorkflowSessionRestoresQueuedInputsAndSettlesClaimedTurns(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	old, _, _, db := newSoloFixture(t, port, 3)
	run := models.Run{ID: "workflow-restart", McpToken: "workflow-token", Status: models.RunStatusRunning}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	id, err := old.OpenWorkflow(t.Context(), flowapi.WorkflowOpen{RunID: run.ID, UserID: "alice", AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resident ready", func() bool {
		row, err := old.Load(id)
		return err == nil && row.Status == models.SoloStatusRunning
	})
	bindWorkflowRun(t, old, run.ID, id)
	store := old.workflowTurns
	for i, name := range []string{"already-replied", "steered", "waiting"} {
		scope := models.WorkflowTurnScope{RunID: run.ID, StateRunID: 1, NodeID: "clarify", TurnID: name}
		payload, err := json.Marshal(soloTurn{ID: name, Text: name, Workflow: &scope})
		if err != nil {
			t.Fatal(err)
		}
		added, err := store.Accept(t.Context(), chatsession.WorkflowReceipt{
			ID: name, SessionID: id, RunID: run.ID, StateRunID: 1, NodeID: "clarify", Position: i, Payload: payload,
		})
		if err != nil || !added {
			t.Fatalf("receipt %s: %t %v", name, added, err)
		}
	}
	started, err := store.Start(t.Context(), id, "already-replied")
	if err != nil || !started {
		t.Fatalf("mark delivered: %t %v", started, err)
	}
	started, err = store.BeginSteer(t.Context(), id, "steered", "attempt")
	if err != nil || !started {
		t.Fatalf("mark steered: %t %v", started, err)
	}
	reply := models.SoloMessage{
		ID: "reply:already-replied", SessionID: id, TurnID: "already-replied", Role: models.SoloMessageRoleAssistant,
		Content: "committed before restart", Status: models.SoloMessageStatusOK, Usage: &models.TokenUsage{OutputTokens: 9},
	}
	if err := db.Create(&reply).Error; err != nil {
		t.Fatal(err)
	}

	restarted := NewSoloService(db, old.sbx, old.agents, old.projects)
	gate := newGateChat(false)
	restarted.SetChatterForTest(gate)
	restarted.RestoreQueuedTurns()
	recovered := waitForWorkflowStatus(t, restarted, id, "already-replied", models.WorkflowTurnSucceeded)
	waitForWorkflowStatus(t, restarted, id, "steered", models.WorkflowTurnStopped)
	waitForWorkflowStatus(t, restarted, id, "waiting", models.WorkflowTurnSucceeded)
	restarted.RestoreQueuedTurns()
	if recovered.Result == nil || recovered.Result.Text != reply.Content || recovered.Result.Usage.OutputTokens != 9 {
		t.Fatalf("recovered reply: %+v", recovered.Result)
	}
	prompts := gate.snapshot()
	if len(prompts) != 1 || prompts[0] != "waiting" {
		t.Fatalf("restored inputs: %q", prompts)
	}
}

func submitWorkflowTestTurn(t *testing.T, solo *SoloService, id string, input flowapi.WorkflowInput) string {
	t.Helper()
	turn, err := solo.SubmitWorkflow(t.Context(), id, input)
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

func waitForWorkflowStatus(t *testing.T, solo *SoloService, id, turn string, status models.WorkflowTurnStatus) *chatsession.WorkflowReceipt {
	t.Helper()
	var found *chatsession.WorkflowReceipt
	waitFor(t, "workflow receipt "+turn+" becomes "+string(status), func() bool {
		found, _ = solo.WorkflowTurn(t.Context(), id, turn)
		return found != nil && found.Status == status
	})
	return found
}
