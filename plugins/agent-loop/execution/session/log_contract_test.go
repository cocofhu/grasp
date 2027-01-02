package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func readLog(t *testing.T, out *bytes.Buffer, event, outcome string) map[string]any {
	t.Helper()
	if strings.Contains(out.String(), "secret-marker") {
		t.Fatal("application input or error in log")
	}
	var entry map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		var ev map[string]any
		if json.Unmarshal(line, &ev) != nil {
			t.Fatal("invalid JSON log")
		}
		if ev["event"] == event {
			if entry != nil {
				t.Fatalf("duplicate %s", event)
			}
			entry = ev
		}
	}
	if entry == nil || entry["outcome"] != outcome || entry["reason"] == nil || entry["reason"] == "" {
		t.Fatalf("expected %s %s, got %v", event, outcome, entry)
	}
	out.Reset()
	return entry
}

func TestCreateBusinessLog(t *testing.T) {
	svc, source := readySource(t)
	in := conversationopsapi.CreateInput{ProjectID: source.ProjectID, AgentName: "agentA", RequestID: "secret-marker-id", Title: "secret-marker"}
	var id string
	for i, want := range []string{"created", "replayed", "rejected"} {
		var out bytes.Buffer
		request := []string{"request-a", "request-b", "request-c"}[i]
		ctx := zerolog.New(&out).With().Str("request_id", request).Logger().WithContext(t.Context())
		if i == 2 {
			in.Title += " changed"
		}
		view, err := svc.Create(ctx, source.UserID, in)
		if i == 2 {
			var conflict *apperr.Error
			if !errors.As(err, &conflict) || conflict.Status != 409 || conflict.Code != apperr.RequestConflict {
				t.Fatal("expected a public conflict")
			}
		} else if err != nil || view == nil || view.ID == "" || i > 0 && view.ID != id {
			t.Fatalf("unexpected creation result %v", err)
		} else {
			id = view.ID
		}
		entry := readLog(t, &out, "conversation.create", want)
		if entry["request_id"] != request || entry["cost_ms"] == nil || entry["stage"] == nil || i == 2 && entry["reason"] != string(creationKeyConflict) {
			t.Fatalf("wrong creation summary %v", entry)
		}
	}
}

func TestRejectionReasons(t *testing.T) {
	for _, reason := range []createReason{workspaceNotReady, sourceProjectMismatch, parentUnavailable, snapshotUnavailable, creationKeyConflict} {
		var out bytes.Buffer
		ctx := zerolog.New(&out).WithContext(t.Context())
		a := creationAttempt{stage: "validation"}
		err := a.rejectCreate(reason, "secret-marker")
		a.record(ctx, time.Now(), err)
		entry := readLog(t, &out, "conversation.create", "rejected")
		if entry["reason"] != string(reason) || entry["stage"] != "validation" {
			t.Fatal(entry)
		}
	}
}

func TestTurnBusinessLog(t *testing.T) {
	var out bytes.Buffer
	ctx := zerolog.New(&out).With().Str("request_id", "request-a").Logger().WithContext(t.Context())
	const id = "server-turn"
	check := func(event, outcome string) {
		t.Helper()
		got := readLog(t, &out, event, outcome)
		if got["turn_id"] != id || got["operation_id"] != gateway.TurnOperation(id) || got["request_id"] != "request-a" {
			t.Fatalf("broken correlation %v", got)
		}
	}
	recordAdmission(ctx, id, false, nil)
	check("turn.admission", "accepted")
	recordAdmission(ctx, id, true, nil)
	check("turn.admission", "replayed")
	recordAdmission(ctx, "", false, apperr.New(409, apperr.RequestConflict, "secret-marker", nil))
	readLog(t, &out, "turn.admission", "rejected")
	recordExecution(ctx, id, "dispatch", "prepared", 8, 0, nil)
	check("turn.execution", "prepared")
	recordExecution(ctx, id, "finish", "returned", 8, time.Second, turnqueue.ErrQueueReplaced)
	check("turn.execution", "superseded")
	recordDelivery(ctx, id, "save", "saved", 0, nil)
	check("turn.delivery", "saved")
	recordDelivery(ctx, id, "confirm", "released", 8, errors.New("secret-marker"))
	check("turn.delivery", "failed")
	recordDelivery(ctx, id, "confirm", "released", 8, context.DeadlineExceeded)
	check("turn.delivery", "failed")
	recordDelivery(ctx, id, "confirm", "released", 8, nil)
	check("turn.delivery", "released")
}

func TestAdmissionBoundary(t *testing.T) {
	svc, row := readySource(t)
	agent := newRestoreChat(true)
	svc.SetChatterForTest(agent)
	defer func() {
		close(agent.release)
		if q := svc.findQueue(row.ID); q != nil {
			waitFor(t, "queue drained", q.Idle)
		}
	}()
	var out bytes.Buffer
	ctx := zerolog.New(&out).With().Str("request_id", "test-receipt").Logger().WithContext(t.Context())
	input := conversationopsapi.TurnInput{ClientMessageID: "secret-marker-key", Text: "secret-marker-text"}
	var id string
	for _, want := range []string{"accepted", "replayed", "rejected"} {
		if want == "rejected" {
			input.Text += " changed"
		}
		ack, err := svc.QueueTurnContext(ctx, row.ID, row.UserID, input)
		entry := readLog(t, &out, "turn.admission", want)
		if entry["request_id"] != "test-receipt" {
			t.Fatal("lost request context")
		}
		if want == "rejected" {
			if err == nil {
				t.Fatal("different content replayed")
			}
			continue
		}
		if err != nil || ack.UserMsgID == "" || id != "" && id != ack.UserMsgID || entry["turn_id"] != ack.UserMsgID ||
			entry["operation_id"] != gateway.TurnOperation(ack.UserMsgID) {
			t.Fatalf("wrong admission receipt %v", err)
		}
		id = ack.UserMsgID
	}
}

// A superseded worker returns from ActiveEpoch before loading the receipt.
// It must report the failed attempt exactly once and preserve the queue error.
func TestEarlyDeliveryRejectionLog(t *testing.T) {
	svc, row := readySource(t)
	chat := &conversationChat{svc: svc, id: row.ID}
	q := &conversationTurn{ID: "server-turn", Claim: "secret-marker-old-claim"}
	var out bytes.Buffer
	ctx := zerolog.New(&out).WithContext(t.Context())
	err := chat.deliverReceipt(ctx, q, &finalReceipt{})
	if !errors.Is(err, turnqueue.ErrQueueReplaced) {
		t.Fatalf("expected loss of ownership, got %v", err)
	}
	entry := readLog(t, &out, "turn.delivery", "superseded")
	if entry["reason"] != "ownership_lost" || entry["turn_id"] != q.ID || entry["stage"] != "confirm" || entry["operation_id"] != gateway.TurnOperation(q.ID) {
		t.Fatalf("incorrect receipt event %v", entry)
	}
}
