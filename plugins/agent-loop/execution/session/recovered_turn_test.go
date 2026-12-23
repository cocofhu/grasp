package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// The observer cannot start a prompt. Holding the bridge open lets the test
// inspect the scope that tools and preview see between replay and completion.
type recoveringGuest struct {
	sandboxops.ProjectRuntime
	entered chan string
	proceed chan struct{}
	result  error
}

func (g *recoveringGuest) ResumeTurn(ctx context.Context, row conversationapi.ChatBinding, _ agentapi.Agent, turnID string, _ *messageapi.ChatExecution, on func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	if g.result == nil {
		on(conversationChunk("g-"+turnID, "agent_message_chunk", "recovered"))
	}
	g.entered <- row.ChatID + "/" + turnID
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-g.proceed:
		return nil, nil, g.result
	}
}

func savedGuestOperation(t *testing.T, result error, reset string) (*Service, conversationschema.Conversation, *recoveringGuest) {
	t.Helper()
	old, sbx, _, db := newConversationFixture(t, 0, 3)
	guest := sandboxschema.Sandbox{Name: "shared", ProjectID: "project", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := db.Create(&guest).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: "recovery", AgentName: "agentA", UserID: "alice", ProjectID: "project", SpaceID: "root", ContextID: "current", ContextResetPending: reset,
		SandboxID: guest.ID, ChatID: "chat", ToolToken: "authorization", Status: sessionstate.Running,
		AppliedConfigurationID: "sandbox-fixture", CurrentConfigurationID: "sandbox-fixture",
		AppliedReasoningEffort: "high", CurrentReasoningEffort: "low"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	const turnID = "request"
	payload, err := json.Marshal(&conversationTurn{ID: turnID, Claim: "owner", Text: "prepare report"})
	if err != nil {
		t.Fatal(err)
	}
	if err := old.runtime.PendingStore().Save(row.ID, []turnqueue.PendingTurn{{ID: turnID, Started: true, Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	if _, err := old.SaveUserMessage(row.ID, conversationturn.UserTurn{ID: turnID, Claim: "owner", Text: "prepare report"}, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	file := attachments.Attachment{ArtifactID: "report", Name: "report.pdf", Revision: 7}
	if err := conversationrecords.NewFileDeliveryReplies(db).AppendDeliveryToReply(t.Context(), row.ID, turnID, row.ContextID, file); err != nil {
		t.Fatal(err)
	}
	g := &recoveringGuest{ProjectRuntime: sbx, entered: make(chan string, 1), proceed: make(chan struct{}), result: result}
	leaveAbandonedHead(t, old, row.ID)
	restarted := New(db, old.sbx, old.agents, old.repositories)
	restarted.SetProjects(old.projects, g)
	return restarted, row, g
}

func TestRecoveredGuestOperation(t *testing.T) {
	t.Run("live", func(t *testing.T) { checkRecoveredGuest(t, nil) })
	t.Run("lost", func(t *testing.T) { checkRecoveredGuest(t, gateway.ErrTurnUnavailable) })
}

func TestCancelRetainsGuestOperationUntilReconnected(t *testing.T) {
	s, row, g := savedGuestOperation(t, nil, "")
	release := sync.OnceFunc(func() { close(g.proceed) })
	defer release()
	var problem *apperr.Error
	if err := s.Cancel(row.ID, row.UserID); !errors.As(err, &problem) || problem.Code != conversationcodes.SessionRecovering || problem.Status != http.StatusServiceUnavailable {
		t.Fatalf("expected a retryable recovery error, got %v", err)
	}
	if pending, started := pendingTurnCount(t, s, row.ID); pending != 1 || started != 1 {
		t.Fatalf("lost the guest operation: %d %d", pending, started)
	}
	s.RestoreQueuedTurns()
	select {
	case key := <-g.entered:
		if key != "chat/request" {
			t.Fatal(key)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not reattach")
	}
	if err := s.Cancel(row.ID, row.UserID); !errors.As(err, &problem) || problem.Status != 503 {
		t.Fatalf("observer without an attached operation accepted cancellation: %v", err)
	}
	if n, started := pendingTurnCount(t, s, row.ID); n != 1 || started != 1 {
		t.Fatalf("lost operation: %d/%d", n, started)
	}
	release()
	waitFor(t, "finished after reattach", s.findQueue(row.ID).Idle)
	if start, err := s.UnfinishedTurnStart(row.ID, "request"); err != nil || !start.IsZero() {
		t.Fatalf("guest operation was not settled: %v %v", start, err)
	}
}

func checkRecoveredGuest(t *testing.T, result error) {
	t.Helper()
	svc, row, g := savedGuestOperation(t, result, "")
	unblock := sync.OnceFunc(func() { close(g.proceed) })
	defer unblock()
	svc.RestoreQueuedTurns()
	select {
	case key := <-g.entered:
		if key != "chat/request" {
			t.Fatalf("resumed %q", key)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("never reattached to the resident chat")
	}
	checkRecoveredScope(t, svc, row, result == nil)
	unblock()
	waitFor(t, "resumed chat completion", func() bool { return svc.lookup(row.ID).sess.Ready() })
	if start, err := svc.UnfinishedTurnStart(row.ID, "request"); err != nil || !start.IsZero() {
		t.Fatalf("completed turn remained resumable: %v %v", start, err)
	}
	if _, err := svc.CurrentArtifactTurn(row.ID); err == nil {
		t.Fatal("completed operation accepted another delivery")
	}
	msgs, err := svc.Messages(row.ID, row.UserID)
	if err != nil || len(msgs) != 2 || msgs[0].ID != "request" || msgs[1].ID != "reply:request" {
		t.Fatalf("incorrect transcript: %d messages, %v", len(msgs), err)
	}
	reply := msgs[1]
	if len(reply.Files) != 1 || reply.Files[0].Revision != 7 {
		t.Fatalf("lost or duplicate attachment: %+v", reply.Files)
	}
	if result == nil {
		if reply.Status != messageapi.ConversationMessageStatusOK || reply.Content != "recovered" || reply.Execution == nil || reply.Execution.ReasoningEffort != row.AppliedReasoningEffort {
			t.Fatalf("recovered turn lost its execution: %+v", reply)
		}
	} else if reply.Status != messageapi.ConversationMessageStatusStopped || msgs[0].Status != messageapi.ConversationMessageStatusStopped {
		t.Fatal("missing operation not settled")
	}
}

func checkRecoveredScope(t *testing.T, svc *Service, row conversationschema.Conversation, live bool) {
	t.Helper()
	turn, err := svc.CurrentArtifactTurn(row.ID)
	if err != nil || turn.SessionID != row.ID || turn.TurnID != "request" || turn.SandboxID != row.SandboxID || turn.ContextID != row.ContextID {
		t.Fatalf("bad recovered scope: %+v %v", turn, err)
	}
	svc.ArtifactDelivered(turn, attachments.ArtifactAttachment{ArtifactID: "report", Revision: 7})
	chat := svc.lookup(row.ID)
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if !chat.events.Empty() != live || (live && (chat.reply.Text() != "recovered" || chat.turnID != turn.TurnID)) {
		t.Fatalf("unexpected live reply: %q, turn=%s", chat.reply.Text(), chat.turnID)
	}
}

func TestArtifactsRefuseInactiveOrUnrelatedOperation(t *testing.T) {
	svc, row, _ := savedGuestOperation(t, nil, "")
	for _, scope := range []string{row.ID, "missing"} {
		if _, err := svc.CurrentArtifactTurn(scope); err == nil {
			t.Fatalf("inactive operation %+v accepted", scope)
		}
	}
	if queue := svc.findQueue(row.ID); queue != nil && len(queue.View().Pending) != 0 {
		t.Errorf("inactive session has pending work")
	}
	for _, update := range []map[string]any{{"project_id": "other"}, {"project_id": row.ProjectID, "sandbox_id": 0}, {"status": sessionstate.Closed}} {
		if err := svc.db.Model(&conversationschema.Conversation{}).Where("id = ?", row.ID).Updates(update).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CurrentArtifactTurn(row.ID); err == nil {
			t.Fatal("accepted an unattached guest")
		}
	}
}

func TestReattachedTurnConsumesOnlyItsOwnSuccessfulReset(t *testing.T) {
	for _, tc := range []struct {
		name, reset string
		replace     bool
		failure     error
		want        string
	}{
		{"new", messageapi.ContextCommandNew, false, nil, ""},
		{"compact", messageapi.ContextCommandCompact, false, nil, ""},
		{"restored", messageapi.ContextRestore, false, nil, ""},
		{"restore retry", messageapi.ContextRestore, false, gateway.ErrTurnUnavailable, messageapi.ContextRestore},
		{"failed", messageapi.ContextCommandCompact, false, gateway.ErrTurnUnavailable, messageapi.ContextCommandCompact},
		{"newer compact", messageapi.ContextCommandCompact, true, nil, messageapi.ContextCommandCompact},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, row, g := savedGuestOperation(t, tc.failure, tc.reset)
			resume := sync.OnceFunc(func() { close(g.proceed) })
			defer resume()
			svc.RestoreQueuedTurns()
			select {
			case <-g.entered:
			case <-time.After(5 * time.Second):
				t.Fatal("no operation resumed")
			}
			if tc.replace {
				// Simulate the pending reset being replaced while the old
				// response drains. Only the resumed turn owns this FIFO.
				if err := svc.db.Model(&row).Updates(map[string]any{
					"context_reset_pending": messageapi.ContextCommandCompact, "context_reset_turn_id": "",
				}).Error; err != nil {
					t.Fatal(err)
				}
			}
			resume()
			waitFor(t, "reattach completion", func() bool { return svc.lookup(row.ID).sess.Ready() })
			after, err := svc.Load(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if after.ContextResetPending != tc.want || (tc.failure == nil && after.ContextResetTurnID != "") {
				t.Fatalf("reset = %q, owner = %q", after.ContextResetPending, after.ContextResetTurnID)
			}
		})
	}
}

type retryGuest struct {
	*recoveringGuest
	attempts int
	partial  bool
	copies   int
}

func (g *retryGuest) ResumeTurn(ctx context.Context, row conversationapi.ChatBinding, a agentapi.Agent, id string, exec *messageapi.ChatExecution, on func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	g.attempts++
	for i := 1; i < g.copies; i++ {
		on(conversationChunk("g-"+id, "agent_message_chunk", "recovered"))
	}
	if g.attempts == 1 {
		if g.partial {
			on(conversationChunk("g-"+id, "agent_message_chunk", "recovered"))
		}
		return nil, nil, gateway.ErrConnClosed
	}
	return g.recoveringGuest.ResumeTurn(ctx, row, a, id, exec, on)
}

func TestResumeRetriesWithSameOperation(t *testing.T) {
	t.Run("begin insert failed", func(t *testing.T) { checkRetryOutput(t, true, -1) })
	t.Run("before output", func(t *testing.T) { checkRetryOutput(t, false, 0) })
	t.Run("after output", func(t *testing.T) { checkRetryOutput(t, true, 0) })
	t.Run("first insert failed", func(t *testing.T) { checkRetryOutput(t, true, 1) })
	t.Run("middle insert failed", func(t *testing.T) { checkRetryOutput(t, true, 2) })
}

func failRetryFrame(t *testing.T, db *gorm.DB, failAt int) func() int {
	t.Helper()
	attempts := 0
	if failAt != 0 {
		err := db.Callback().Create().Before("gorm:create").Register("test:drop_chunk", func(tx *gorm.DB) {
			frame, ok := tx.Statement.Dest.(*turnqueueschema.ChatStreamFrame)
			if !ok {
				return
			}
			if failAt == -1 && frame.Kind == int(turnqueue.KeepBegin) {
				attempts++
				if attempts == 1 {
					_ = tx.AddError(errors.New("transient begin failure"))
				}
			}
			if failAt > 0 && bytes.Contains(frame.Body, []byte("recovered")) {
				attempts++
				if attempts == failAt {
					_ = tx.AddError(errors.New("transient insert failure"))
				}
			}
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return func() int { return attempts }
}

func checkRetryOutput(t *testing.T, partial bool, failAt int) {
	s, row, g := savedGuestOperation(t, nil, "")
	copies := 1
	if failAt == 2 {
		copies = 3
	}
	frameAttempts := failRetryFrame(t, s.db, failAt)
	guest := &retryGuest{recoveringGuest: g, partial: partial, copies: copies}
	s.env = guest
	release := sync.OnceFunc(func() { close(g.proceed) })
	defer release()
	s.RestoreQueuedTurns()
	select {
	case key := <-g.entered:
		if key != "chat/request" || guest.attempts != 2 {
			t.Fatalf("retry: %s, %d", key, guest.attempts)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not retry observer")
	}
	if n, active := pendingTurnCount(t, s, row.ID); n != 1 || active != 1 {
		t.Fatal("lost active operation")
	}
	if start, err := s.UnfinishedTurnStart(row.ID, "request"); err != nil || start.IsZero() {
		t.Fatalf("premature settlement: %v %v", start, err)
	}
	peer := turnqueue.NewStream(32)
	peer.Bind(s.runtime.PendingStore(), row.ID)
	if err := peer.CatchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := s.runtime.PendingStore().ReadQueue(t.Context(), row.ID, true)
	if err != nil || len(rows) == 0 {
		t.Fatal(err)
	}
	if ok, err := peer.MatchesActivation(t.Context(), rows[0]); !ok || err != nil {
		t.Fatal("missing operation start", err)
	}
	ch, stop := peer.Subscribe(func() (map[string]any, bool) { return nil, true }, -1)
	stop()
	count := 0
	for ev := range ch {
		if ev.Type == turnqueue.FrameAcp {
			count += bytes.Count(ev.Data, []byte("recovered"))
		}
	}
	if attempts := frameAttempts(); count != copies || failAt != 0 && attempts != copies+1 {
		t.Fatalf("peer saw %d copies of replay in %d attempts", count, attempts)
	}
	release()
	waitFor(t, "finished after retry", s.findQueue(row.ID).Idle)
	messages, err := s.Messages(row.ID, row.UserID)
	if err != nil || len(messages) != 2 || messages[1].Content != strings.Repeat("recovered", copies) || messages[1].Status != messageapi.ConversationMessageStatusOK {
		t.Fatalf("retry result: %+v %v", messages, err)
	}
}

type lostCancelAckGuest struct {
	*recoveringGuest
	client *gateway.ACPClient
	first  bool
}

func (g *lostCancelAckGuest) SessionClient(string) *gateway.ACPClient { return g.client }
func (g *lostCancelAckGuest) ResumeTurn(ctx context.Context, row conversationapi.ChatBinding, a agentapi.Agent, id string, exec *messageapi.ChatExecution, on func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	if g.first {
		g.first = false
		g.entered <- id
		select {
		case <-ctx.Done():
			return nil, nil, gateway.ErrResumePending
		case <-g.proceed:
			return nil, nil, gateway.ErrTurnUnavailable
		}
	}
	return g.recoveringGuest.ResumeTurn(ctx, row, a, id, exec, on)
}

func TestRecoveredCancellationSurvivesLostAck(t *testing.T) {
	s, row, g := savedGuestOperation(t, context.Canceled, "")
	release := sync.OnceFunc(func() { close(g.proceed) })
	defer release()
	client := new(gateway.ACPClient)
	client.SeedBridgeForTest(gateway.BridgeState{}, "", "g-request")
	s.env = &lostCancelAckGuest{recoveringGuest: g, client: client, first: true}
	s.RestoreQueuedTurns()
	waitFor(t, "operation attached", func() bool { return len(g.entered) == 1 })
	<-g.entered
	if err := s.Cancel(row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "observer reconnected after lost ack", func() bool { return len(g.entered) == 1 })
	stored, _, err := s.runtime.PendingStore().Load()
	if err != nil || len(stored[row.ID]) != 1 {
		t.Fatalf("cancel checkpoint missing: %v", err)
	}
	var turn conversationTurn
	if err := json.Unmarshal(stored[row.ID][0].Payload, &turn); err != nil || !turn.CancelOnResume || turn.ID != "request" {
		t.Fatalf("cancel checkpoint: %+v %v", turn, err)
	}
	if start, err := s.UnfinishedTurnStart(row.ID, "request"); err != nil || start.IsZero() {
		t.Fatal("reported stopped before cancellation acknowledgement")
	}
	release()
	waitFor(t, "cancel acknowledged", s.findQueue(row.ID).Idle)
	messages, err := s.Messages(row.ID, row.UserID)
	if err != nil || len(messages) != 2 || messages[1].Status != messageapi.ConversationMessageStatusStopped {
		t.Fatalf("cancel result: %+v %v", messages, err)
	}
}

func TestStoppedRecoverySettlesOnlyUnfinishedGuestReplies(t *testing.T) {
	for _, status := range []messageapi.ConversationMessageStatus{messageapi.ConversationMessageStatusStopped, messageapi.ConversationMessageStatusOK} {
		t.Run(string(status), func(t *testing.T) {
			svc, row, guest := savedGuestOperation(t, nil, "")
			defer close(guest.proceed)
			if err := svc.db.Model(&row).Update("status", sessionstate.Closed).Error; err != nil {
				t.Fatal(err)
			}
			userStatus := messageapi.ConversationMessageStatusStopped
			if status == messageapi.ConversationMessageStatusOK {
				userStatus = messageapi.ConversationMessageStatusUnset
				if err := svc.db.Model(&conversationschema.ConversationMessage{}).Where("id = ?", "reply:request").Update("status", status).Error; err != nil {
					t.Fatal(err)
				}
			}
			svc.RestoreQueuedTurns()
			msgs, err := svc.Messages(row.ID, row.UserID)
			if err != nil || len(msgs) != 2 || msgs[0].Status != userStatus || msgs[1].Status != status || len(msgs[1].Files) != 1 {
				t.Fatalf("unexpected transcript after shutdown: %+v %v", msgs, err)
			}
			if n, _ := pendingTurnCount(t, svc, row.ID); n != 0 || svc.findQueue(row.ID) != nil {
				t.Fatal("reopened a stopped session")
			}
		})
	}
}

func TestLiveObserverSeesTakeoverEpoch(t *testing.T) {
	first, row, guest := savedGuestOperation(t, nil, "")
	releaseFirst := sync.OnceFunc(func() { close(guest.proceed) })
	defer releaseFirst()
	viewer := New(first.db, first.sbx, first.agents, first.repositories)
	frames, stop, err := viewer.Subscribe(row.ID, row.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	next := New(first.db, first.sbx, first.agents, first.repositories)
	second := &recoveringGuest{ProjectRuntime: guest.ProjectRuntime, entered: make(chan string, 1), proceed: make(chan struct{})}
	next.SetProjects(first.projects, second)
	release := sync.OnceFunc(func() { close(second.proceed) })
	defer release()
	first.RestoreQueuedTurns()
	a := replayedEpoch(t, frames)
	leaveAbandonedHead(t, first, row.ID)
	next.RestoreQueuedTurns()
	b := replayedEpoch(t, frames)
	if a <= 0 || b <= a {
		t.Fatalf("missing distinct execution epochs: %d -> %d", a, b)
	}
	release()
	waitFor(t, "new owner finished", next.findQueue(row.ID).Idle)
	releaseFirst()
	waitFor(t, "former owner stopped", first.findQueue(row.ID).Idle)
}

func replayedEpoch(t *testing.T, frames <-chan turnqueue.Event) int64 {
	t.Helper()
	deadline := time.After(5 * time.Second)
	var epoch int64
	for {
		select {
		case event, ok := <-frames:
			if !ok {
				t.Fatal("stream closed")
			}
			if event.Event == turnqueue.EventTurnBegin {
				epoch, _ = event.Frame()["executionEpoch"].(int64)
			}
			if event.Type == turnqueue.FrameAcp && bytes.Contains(event.Data, []byte("recovered")) {
				return epoch
			}
		case <-deadline:
			t.Fatal("missing replay")
		}
	}
}
