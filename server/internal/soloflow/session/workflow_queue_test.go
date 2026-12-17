package session

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/soloflow"
	flowapi "github.com/cocofhu/grasp/internal/soloflow/api"
)

func TestWorkflowQueuePersistsSteeringOutcome(t *testing.T) {
	for _, tc := range []struct {
		name        string
		bridge      sandbox.SteerStatus
		result      chatsession.SteerOutcome
		promptCount int
	}{
		{"joined", sandbox.SteerDelivered, chatsession.SteerOutcomeJoined, 1},
		{"declined", sandbox.SteerDeclined, chatsession.SteerOutcomeQueued, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testWorkflowSteer(t, tc.bridge, tc.result, tc.promptCount)
		})
	}
}

func testWorkflowSteer(t *testing.T, bridge sandbox.SteerStatus, want chatsession.SteerOutcome, promptCount int) {
	t.Helper()
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, _, db := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, solo, "workflow-steer")
	chat := &workflowSteerChat{steerChat: &steerChat{gateChat: newGateChat(true), status: bridge}}
	t.Cleanup(chat.release)
	solo.SetChatterForTest(chat)

	active := submitWorkflowTestTurn(t, solo, row.ID, workflowMessage(row, "active-input"))
	waitFor(t, "active Agent prompt", chat.started)
	queuedInput := workflowMessage(row, "next-input")
	queued := submitWorkflowTestTurn(t, solo, row.ID, queuedInput)
	chat.beforeSteer = func() {
		receipt, err := solo.WorkflowTurn(t.Context(), row.ID, queued)
		if err != nil || receipt == nil || receipt.Status != models.WorkflowTurnSteering {
			t.Errorf("steer sent before saving a delivery claim: %+v, %v", receipt, err)
		}
		scope, ok, err := soloflow.WorkflowArtifactScope(db)(t.Context(), *row.RunID)
		if err != nil || !ok || scope.TurnID != active || scope.StateRunID != queuedInput.StateRunID {
			t.Errorf("a steer changed the artifact writer's active receipt: %+v, %t, %v", scope, ok, err)
		}
	}
	result, err := solo.SteerQueued(t.Context(), row.ID, "alice", queued)
	if err != nil || result != want {
		t.Fatalf("steer: %q, %v, want %q", result, err, want)
	}
	if got := chat.steered(); len(got) != 1 || got[0] != queuedInput.Message.Text {
		t.Fatalf("steered inputs: %v", got)
	}
	if want == chatsession.SteerOutcomeJoined {
		receipt := waitForWorkflowStatus(t, solo, row.ID, queued, models.WorkflowTurnJoined)
		if receipt.Result == nil || receipt.Result.JoinedTurnID != active {
			t.Fatalf("joined receipt lost its active turn: %+v", receipt.Result)
		}
	} else {
		waitForWorkflowStatus(t, solo, row.ID, queued, models.WorkflowTurnQueued)
		chat.release()
		waitForWorkflowStatus(t, solo, row.ID, queued, models.WorkflowTurnSucceeded)
	}
	waitForWorkflowStatus(t, solo, row.ID, active, models.WorkflowTurnSucceeded)
	waitFor(t, "workflow queue idle", solo.findQueue(row.ID).Ready)
	if retry := submitWorkflowTestTurn(t, solo, row.ID, queuedInput); retry != queued {
		t.Fatalf("request retry returned %q, want %q", retry, queued)
	}
	if prompts := chat.snapshot(); len(prompts) != promptCount {
		t.Fatalf("delivered inputs: %q", prompts)
	}
}

type workflowSteerChat struct {
	*steerChat
	beforeSteer func()
}

func (c *workflowSteerChat) Steer(ctx context.Context, id uint, text string, images []models.PromptImage) (sandbox.SteerStatus, error) {
	c.beforeSteer()
	return c.steerChat.Steer(ctx, id, text, images)
}

func TestWorkflowQueueCancelAndCloseKeepStableReceipts(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, _, _ := newSoloFixture(t, port, 3)
	row := openReadyWorkflow(t, solo, "workflow-cancel")
	gate := newGateChat(true)
	t.Cleanup(gate.release)
	solo.SetChatterForTest(gate)

	active := submitWorkflowTestTurn(t, solo, row.ID, workflowMessage(row, "cancel-active"))
	waitFor(t, "active Agent prompt", gate.started)
	confirm := workflowMessage(row, "withdraw-confirmation")
	confirm.AllowCompletion = true
	removed := submitWorkflowTestTurn(t, solo, row.ID, confirm)
	if err := solo.RemoveQueued(row.ID, row.UserID, removed); err != nil {
		t.Fatal(err)
	}
	receipt := waitForWorkflowStatus(t, solo, row.ID, removed, models.WorkflowTurnStopped)
	if receipt.Result == nil || !receipt.Result.UserStopped || !receipt.Result.NotDispatched || len(receipt.Payload) != 0 {
		t.Fatalf("withdrawal did not revoke permission to complete: %+v", receipt)
	}
	if retry := submitWorkflowTestTurn(t, solo, row.ID, confirm); retry != removed {
		t.Fatalf("withdrawn confirmation was submitted again: %q", retry)
	}

	input := workflowMessage(row, "cancel-pending")
	queued := submitWorkflowTestTurn(t, solo, row.ID, input)
	if err := solo.CancelWorkflowTurn(t.Context(), row.ID, true); err != nil {
		t.Fatal(err)
	}
	waitForWorkflowStatus(t, solo, row.ID, active, models.WorkflowTurnStopped)
	dropped := waitForWorkflowStatus(t, solo, row.ID, queued, models.WorkflowTurnStopped)
	if dropped.Result != nil && dropped.Result.UserStopped {
		t.Fatal("queue cleanup was recorded as a user withdrawal")
	}
	waitFor(t, "cancelled queue idle", solo.findQueue(row.ID).Ready)
	if err := solo.CloseWorkflow(t.Context(), row.ID); err != nil {
		t.Fatal(err)
	}
	closed, err := solo.Load(row.ID)
	if err != nil || closed.Status != models.SoloStatusClosed {
		t.Fatalf("close status: %+v, %v", closed, err)
	}
	if retry := submitWorkflowTestTurn(t, solo, row.ID, input); retry != queued || gate.count() != 1 {
		t.Fatalf("cancelled request re-entered the FIFO: id=%q prompts=%d", retry, gate.count())
	}
	_, err = solo.SubmitWorkflow(t.Context(), row.ID, workflowMessage(row, "after-close"))
	var coded *apperr.Error
	if !errors.As(err, &coded) || coded.Code != apperr.SessionClosed {
		t.Fatalf("new input after close: %v", err)
	}
}

func TestWorkflowStoppingTheActiveTurnKeepsPendingInputs(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, _, _, _ := newSoloFixture(t, port, 3)
	chat := newGateChat(true)
	t.Cleanup(chat.release)
	solo.SetChatterForTest(chat)
	row := openReadyWorkflow(t, solo, "workflow-stop-active")

	active := submitWorkflowTestTurn(t, solo, row.ID, workflowMessage(row, "active"))
	waitFor(t, "active Agent prompt", chat.started)
	waiting := submitWorkflowTestTurn(t, solo, row.ID, workflowMessage(row, "waiting"))
	if err := solo.CancelWorkflowTurn(t.Context(), row.ID, false); err != nil {
		t.Fatal(err)
	}
	stopped := waitForWorkflowStatus(t, solo, row.ID, active, models.WorkflowTurnStopped)
	next := waitForWorkflowStatus(t, solo, row.ID, waiting, models.WorkflowTurnSucceeded)
	if stopped.Result == nil || !stopped.Result.UserStopped || next.Result == nil || next.Result.UserStopped {
		t.Fatal("user stop must persist only for the active turn")
	}
	if prompts := chat.snapshot(); len(prompts) != 2 || prompts[1] != "waiting" {
		t.Fatalf("pending input was lost after stopping the active turn: %q", prompts)
	}
}

func workflowMessage(row models.SoloSession, request string) flowapi.WorkflowInput {
	return flowapi.WorkflowInput{
		RunID: *row.RunID, StateRunID: 1, NodeID: "clarify", RequestID: request,
		Message: models.CompositeText{Text: request},
	}
}
