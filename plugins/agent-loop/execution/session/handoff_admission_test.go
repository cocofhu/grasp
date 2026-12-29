package session

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func TestHandoffWaitsForWorkspaceWriterBeforeCreatingReceipt(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	agent := newRestoreChat(false)
	s.SetChatterForTest(agent)
	ctx := t.Context()
	leases := sandboxrecords.NewRecords(s.db)
	if err := leases.AcquireWorkspace(ctx, source.SandboxID, "peer", true, time.Minute); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"requestId": "handoff-save", "prompt": "review", "agentName": source.AgentName}
	_, err := s.handoff().Execute(ctx, source.ID, fixtureBearer(source.ChatID), args)
	if problem, ok := errors.AsType[*apperr.Error](err); !ok || problem.Status != http.StatusConflict || problem.Code != conversationcodes.WorkspaceRecovering {
		t.Fatalf("expected retryable admission conflict: %v", err)
	}
	assertSettledHandoffRows(t, s.db, 0, 0)
	if err := leases.ReleaseWorkspace(ctx, source.SandboxID, "peer"); err != nil {
		t.Fatal(err)
	}
	target := runWorkspaceTool(t, s.firstTurnFixture, source, args)
	waitFor(t, "handoff after save", s.findQueue(target.TargetSessionID).Idle)
	if retry := runWorkspaceTool(t, s.firstTurnFixture, source, args); retry != target {
		t.Fatalf("retry changed target: %+v / %+v", retry, target)
	}
	assertCompletedHandoff(t, s, target.TargetSessionID, source.UserID, "review", agent.seen())
}

func TestHandoffUserMessageFailureRollsBackAndRetriesAfterRestart(t *testing.T) {
	for _, tc := range []struct {
		name, reject string
	}{
		{"insert error", "RAISE(ABORT, 'user message insert failed')"},
		{"no row inserted", "RAISE(IGNORE)"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkHandoffInsertFailure(t, tc.reject) })
	}
}

func checkHandoffInsertFailure(t *testing.T, reject string) {
	t.Helper()
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	chat := newRestoreChat(false)
	s.SetChatterForTest(chat)
	// Exercise SQLite itself, including a skipped insert that returns no error.
	if err := s.db.Exec(`CREATE TRIGGER reject_handoff BEFORE INSERT ON conversation_messages
		WHEN NEW.role = 'user' AND EXISTS (
			SELECT 1 FROM conversations WHERE id = NEW.session_id AND source_session_id <> ''
		)
		BEGIN SELECT ` + reject + `; END`).Error; err != nil {
		t.Fatal(err)
	}

	const prompt = "review"
	args := map[string]any{"requestId": "stable", "agentName": source.AgentName, "prompt": prompt}
	out, err := s.handoff().Execute(t.Context(), source.ID, fixtureBearer(source.ChatID), args)
	waitFor(t, "failed handoff idle", func() bool { return s.ActiveCount() == 0 })
	if err == nil || out != "" {
		t.Fatalf("handoff accepted a missing user message: %q, %v", out, err)
	}
	assertSettledHandoffRows(t, s.db, 0, 0)
	if seen := chat.seen(); len(seen) != 0 {
		t.Fatalf("failed handoff ran %v", seen)
	}

	if err := s.db.Exec("DROP TRIGGER reject_handoff").Error; err != nil {
		t.Fatal(err)
	}
	restarted := New(s.db, s.sbx, s.agents, s.repositories)
	restarted.SetProjects(s.projects, s.env)
	restarted.SetChatterForTest(chat)
	restarted.RestoreQueuedTurns()
	result := runWorkspaceTool(t, restarted.firstTurnFixture, source, args)
	queue := restarted.findQueue(result.TargetSessionID)
	if !result.Ready || result.TargetSessionID == source.ID || queue == nil {
		t.Fatalf("retry did not start a new target: %+v", result)
	}
	waitFor(t, "retried handoff idle", queue.Idle)
	if replay := runWorkspaceTool(t, restarted.firstTurnFixture, source, args); replay != result {
		t.Fatalf("replay returned %+v, want %+v", replay, result)
	}
	waitFor(t, "replayed handoff idle", queue.Idle)
	assertCompletedHandoff(t, restarted, result.TargetSessionID, source.UserID, prompt, chat.seen())
}

func TestHandoffRestoresCommittedPromptBeforeWorkerStarts(t *testing.T) {
	for _, when := range []string{"before startup", "after initial scan", "after first recovery", "truncated prompt"} {
		t.Run(when, func(t *testing.T) { checkCommittedHandoff(t, when) })
	}
}

func checkCommittedHandoff(t *testing.T, when string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("GRASP_TEST_S3", "") // The corruption case truncates a real local payload.
	s, source := readySourceOn(t, turnFixture(t, 1, root))
	setGrants(t, s, "send_message")
	chat := newRestoreChat(false)
	successor := func() *Service {
		next := New(s.db, s.sbx, s.agents, s.repositories)
		next.SetProjects(s.projects, s.env)
		next.SetChatterForTest(chat)
		return next
	}
	var restarted *Service
	if when != "before startup" {
		restarted = successor()
		if when == "after first recovery" {
			restarted.RecoverSessions(t.Context())
		}
	}
	// Stop at the first worker acquisition, after the real transaction has
	// committed and before the queue can mark the turn as started.
	crash := errors.New("process exit before dispatch")
	publisher := &Service{
		selection: s.selection, conversationRows: s.conversationRows, sbx: s.sbx,
		agents: s.agents, projects: s.projects, env: s.env, requireTool: s.requireTool,
	}
	publisher.runtime = conversationops.NewRuntime(&publisher.mu, s.runtime.PendingStore(), conversationops.RuntimePorts[conversationChat]{
		ChatReady: func() bool { return true },
		NewChat:   func(string) *conversationChat { panic(crash) },
	})
	const prompt = "review after restart"
	args := map[string]any{"requestId": "stable", "agentName": source.AgentName, "prompt": prompt}
	func() {
		defer func() {
			if got := recover(); got != crash {
				t.Fatalf("expected exit before dispatch, got %v", got)
			}
		}()
		runWorkspaceTool(t, publisher.firstTurnFixture, source, args)
	}()
	var user conversationschema.ConversationMessage
	if err := s.db.Where("role = ?", messageapi.ConversationMessageRoleUser).Take(&user).Error; err != nil || user.Content != prompt {
		t.Fatalf("missing committed prompt: %v, %v", user, err)
	}
	if total, started := pendingTurnCount(t, s, user.SessionID); total != 1 || started != 0 {
		t.Fatalf("expected one waiting turn, got %d turns, %d started", total, started)
	}

	if restarted == nil {
		restarted = successor()
	}
	if when == "truncated prompt" {
		checkTruncatedHandoff(t, restarted, user, source.UserID, root)
		if result := runWorkspaceTool(t, restarted.firstTurnFixture, source, args); !result.Ready || result.TargetSessionID != user.SessionID || len(chat.seen()) != 0 {
			t.Fatalf("retry changed target or executed a damaged prompt: %+v", result)
		}
	}
	restarted.RecoverSessions(t.Context())
	restarted.RecoverSessions(t.Context())
	result := runWorkspaceTool(t, restarted.firstTurnFixture, source, args)
	queue := restarted.findQueue(user.SessionID)
	if !result.Ready || result.TargetSessionID != user.SessionID || queue == nil {
		t.Fatalf("replay lost committed target: %+v", result)
	}
	waitFor(t, "restored handoff idle", queue.Idle)
	assertCompletedHandoff(t, restarted, user.SessionID, source.UserID, prompt, chat.seen())
	if _, err := restarted.QueueTurn(user.SessionID, source.UserID, conversationopsapi.TurnInput{ClientMessageID: "followup", Text: "follow up"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "follow-up completed", queue.Idle)
	if seen := chat.seen(); len(seen) != 2 || seen[1] != "follow up" {
		t.Fatalf("unexpected executions after recovery: %v", seen)
	}
}

func TestHandoffDispatchCheckpointFailureDoesNotCallAgent(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	chat := newRestoreChat(false)
	s.SetChatterForTest(chat)
	var injected atomic.Bool
	if err := s.db.Callback().Update().Before("gorm:update").Register("test:fail-dispatch", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*turnqueueschema.ChatPendingTurn)
		if !ok || !row.Started {
			return
		}
		var q conversationTurn
		if json.Unmarshal(row.Payload, &q) == nil && q.HandoffContextID == nil {
			injected.Store(true)
			_ = tx.AddError(errors.New("dispatch checkpoint unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"agentName": source.AgentName, "prompt": "review"}
	target := runWorkspaceTool(t, s.firstTurnFixture, source, args)
	waitFor(t, "failed checkpoint settled", s.findQueue(target.TargetSessionID).Idle)
	if !injected.Load() || len(chat.seen()) != 0 {
		t.Fatalf("checkpoint failure injected=%v, agent calls=%v", injected.Load(), chat.seen())
	}
	rows, err := s.Messages(target.TargetSessionID, source.UserID)
	if err != nil || len(rows) != 2 || rows[1].Status != messageapi.ConversationMessageStatusFailed || rows[1].TurnID != rows[0].ID {
		t.Fatalf("missing visible dispatch failure: %+v, %v", rows, err)
	}
}

func assertCompletedHandoff(t *testing.T, s *Service, target, owner, prompt string, seen []string) {
	t.Helper()
	assertSettledHandoffRows(t, s.db, 1, 1)
	assertHandoffTranscript(t, s, target, owner, prompt, seen)
}

func assertHandoffTranscript(t *testing.T, s *Service, target, owner, prompt string, seen []string) {
	t.Helper()
	if len(seen) != 1 || seen[0] != prompt {
		t.Fatalf("unexpected executions %v", seen)
	}
	rows, err := s.Messages(target, owner)
	if err != nil || len(rows) != 2 || rows[0].Role != messageapi.ConversationMessageRoleUser || rows[0].Content != prompt ||
		rows[1].Role != messageapi.ConversationMessageRoleAssistant || rows[1].TurnID != rows[0].ID || rows[1].Status != messageapi.ConversationMessageStatusOK {
		t.Fatalf("unexpected transcript %+v, %v", rows, err)
	}
}

func assertSettledHandoffRows(t *testing.T, db *gorm.DB, targets, receipts int64) {
	t.Helper()
	check := func(model any, want int64) {
		t.Helper()
		var n int64
		if err := db.Model(model).Count(&n).Error; err != nil || n != want {
			t.Fatalf("%T count = %d, want %d, err=%v", model, n, want, err)
		}
	}
	// Only the source session and its creation key predate the handoff.
	check(&conversationschema.Conversation{}, 1+targets)
	check(&conversationschema.ConversationCreationKey{}, 1+targets)
	check(&conversationschema.ConversationMessage{}, 2*targets)
	check(&turnqueueschema.ChatPendingTurn{}, 0)
	check(&turnqueueschema.ChatReceipt{}, receipts)
}
