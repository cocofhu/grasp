package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
)

func TestWorkflowPrivateInputStaysOffQueueAndTranscript(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	svc, _, _, db := newSoloFixture(t, port, 4)
	gate := newGateChat(true)
	svc.SetChatterForTest(gate)
	t.Cleanup(gate.release)
	row := openReadyWorkflow(t, svc, "private-run")
	const private = "synthetic-private-instruction"
	in := workflowMessage(row, "Run this step")
	in.AllowCompletion = true
	in.Instruction = private
	in.InstructionImages = []models.PromptImage{{Ref: "blob:private-image", MimeType: "image/png"}}
	if id, err := svc.SubmittedWorkflowID(t.Context(), row.ID, in.RunID, in.RequestID); id != "" || err != nil {
		t.Fatalf("unexpected prior receipt: %q %v", id, err)
	}
	id := submitWorkflowTestTurn(t, svc, row.ID, in)
	waitFor(t, "active workflow input", gate.started)
	if got := gate.snapshot(); len(got) != 1 || !strings.Contains(got[0], private) {
		t.Fatal("Agent did not get private input")
	}
	if got, err := svc.SubmittedWorkflowID(t.Context(), row.ID, in.RunID, in.RequestID); got != id || err != nil {
		t.Fatalf("lookup: %q %v", got, err)
	}
	events, stop, err := svc.Subscribe(row.ID, row.UserID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	frame := <-events
	if frame.Event != "queue_state" {
		t.Fatalf("unexpected initial frame: %s", frame.Event)
	}
	check := func(label string, value any) {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if !strings.Contains(text, in.Message.Text) || strings.Contains(text, private) || strings.Contains(text, "private-image") {
			t.Fatalf("unexpected public %s", label)
		}
	}
	check("active queue", frame.Frame())
	gate.release()
	waitForWorkflowStatus(t, svc, row.ID, id, models.WorkflowTurnSucceeded)
	messages, err := svc.Transcript(row.ID, row.UserID)
	if err != nil {
		t.Fatal(err)
	}
	check("transcript", messages)
	var user models.SoloMessage
	if err := db.Take(&user, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	check("stored user message", user)
}

func TestWorkflowCommandValidationMatchesSubmission(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	svc, _, _, _ := newSoloFixture(t, port, 4)
	row := openReadyWorkflow(t, svc, "commands")
	for _, tc := range []struct {
		text string
		want apperr.Code
	}{
		{"/skill", apperr.SkillRequired}, {"/skill not-installed", apperr.SkillNotFound},
	} {
		in := workflowMessage(row, tc.text)
		validateErr := svc.ValidateWorkflowInput(row.AgentName, in)
		_, submitErr := svc.SubmitWorkflow(t.Context(), row.ID, in)
		for _, err := range []error{validateErr, submitErr} {
			var coded *apperr.Error
			if !errors.As(err, &coded) || coded.Code != tc.want {
				t.Fatalf("command %q returned %v", tc.text, err)
			}
		}
	}
}

func TestWorkflowInstructionAndUserImagesReachAgentTogether(t *testing.T) {
	q := &soloTurn{Text: "message", Instruction: "node requirement", InstructionImages: []models.PromptImage{{Ref: "blob:var"}}, Images: []models.PromptImage{{Ref: "blob:user"}}}
	var svc SoloService
	in := svc.buildTurnInput("session", q, nil, soloTurnPrep{row: &models.SoloSession{}})
	if in.Err != nil || len(in.Images) != 2 || in.Images[0].Ref != "blob:var" || in.Images[1].Ref != "blob:user" || !strings.Contains(in.Prompt, "node requirement\n\nmessage") {
		t.Fatal("incomplete agent prompt")
	}
	if len(q.Images) != 1 || q.Images[0].Ref != "blob:user" {
		t.Fatal("changed the visible images")
	}
}

type failedChoiceChat struct {
	*gateChat
	calls atomic.Int32
}

func (c *failedChoiceChat) ChatWithTimeout(ctx context.Context, id uint, text string, images []models.PromptImage, timeout time.Duration, exec *models.ChatExecution, stream func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	if c.calls.Add(1) == 1 {
		return nil, nil, errors.New("tool input is invalid JSON")
	}
	return c.gateChat.ChatWithTimeout(ctx, id, text, images, timeout, exec, stream)
}

func TestWorkflowChoiceErrorVisibleAndNextReplySucceeds(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	svc, _, _, _ := newSoloFixture(t, port, 4)
	chat := &failedChoiceChat{gateChat: newGateChat(false)}
	svc.SetChatterForTest(chat)
	row := openReadyWorkflow(t, svc, "choice-error")
	turn := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "choice"))
	waitForWorkflowStatus(t, svc, row.ID, turn, models.WorkflowTurnFailed)
	transcript, err := svc.Transcript(row.ID, row.UserID)
	if err != nil {
		t.Fatal(err)
	}
	visible := false
	for _, m := range transcript {
		if m.Role == string(models.SoloMessageRoleAssistant) && m.Status == string(models.SoloMessageStatusFailed) && m.Error != "" {
			visible = true
		}
	}
	if !visible {
		t.Fatal("missing error on the failed assistant reply")
	}
	next := submitWorkflowTestTurn(t, svc, row.ID, workflowMessage(row, "next turn"))
	waitForWorkflowStatus(t, svc, row.ID, next, models.WorkflowTurnSucceeded)
	if chat.calls.Load() != 2 {
		t.Fatal("unexpected resubmission")
	}
}
