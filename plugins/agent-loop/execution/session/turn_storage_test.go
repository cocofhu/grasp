package session

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/link"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func TestRetryFirstUserInsertWithSameReceipt(t *testing.T) {
	s, row := readySource(t)
	agent := newRestoreChat(false)
	s.SetChatterForTest(agent)
	var attempts atomic.Int32
	if err := s.db.Callback().Create().Before("gorm:create").Register("test:fail_user_once", func(tx *gorm.DB) {
		if m, ok := tx.Statement.Dest.(*conversationschema.ConversationMessage); ok && m.Role == messageapi.ConversationMessageRoleUser && attempts.Add(1) == 1 {
			_ = tx.AddError(errors.New("one transient user write failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	in := conversationopsapi.TurnInput{ClientMessageID: "retry-user", Text: "please run once"}
	a, err := s.QueueTurn(row.ID, row.UserID, in)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "idle", s.findQueue(row.ID).Idle)
	b, err := s.QueueTurn(row.ID, row.UserID, in)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "idle", s.findQueue(row.ID).Idle)
	n, _ := pendingTurnCount(t, s, row.ID)
	states, err := s.TurnStates(t.Context(), row.ID, row.UserID, []string{a.UserMsgID})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("receipt reused=%t user INSERT attempts=%d model calls=%d pending=%d state=%s", a.UserMsgID == b.UserMsgID, attempts.Load(), len(agent.seen()), n, states[a.UserMsgID])
	if a.UserMsgID != b.UserMsgID || attempts.Load() != 2 || n != 0 || states[a.UserMsgID] != conversationapi.TurnSucceeded || len(agent.seen()) != 1 {
		t.Error("acknowledged turn lost after one failed INSERT")
	}
}

func TestImplicitColdWakeConsumesRestoreOnce(t *testing.T) {
	s, row := readySource(t)
	agent := newRestoreChat(false)
	s.SetChatterForTest(agent)
	sb := s.sbx.(*conversationFixtureResident).SandboxService
	store, err := databasetest.NewBucket(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	sb.SetBackupStore(store)
	var archives, restores atomic.Int32
	t.Cleanup(s.sbx.(*conversationFixtureResident).commands.Set(func(_ context.Context, cmd string, in io.Reader) ([]byte, error) {
		if strings.Contains(cmd, "'--stamp'") {
			return []byte(strings.Repeat("a", 64)), nil
		}
		if strings.Contains(cmd, "'bash' '-s' '--'") && strings.Contains(cmd, "node_modules") {
			archives.Add(1)
			return []byte("test-archive"), nil
		}
		if strings.Contains(cmd, "-xzf") {
			restores.Add(1)
			_, err := io.Copy(io.Discard, in)
			return nil, err
		}
		return nil, nil
	}))
	send := func(text string) {
		if _, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: text, Text: text}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "idle", s.findQueue(row.ID).Idle)
	}
	send("base-marker")
	if err := sb.Stop(t.Context(), row.SandboxID); err != nil {
		t.Fatal(err)
	}
	send("wake-me")
	fresh, err := s.Load(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	send("follow-up")
	got := agent.seen()
	if len(got) != 3 || !strings.Contains(got[1], "base-marker") || restores.Load() != 1 {
		t.Fatalf("invalid setup: archives=%d restores=%d prompts=%q", archives.Load(), restores.Load(), got)
	}
	t.Logf("archives=%d restores=%d pending after wake=%q owner=%q first prompt bytes=%d follow-up bytes=%d", archives.Load(), restores.Load(), fresh.ContextResetPending, fresh.ContextResetTurnID, len(got[1]), len(got[2]))
	if fresh.ContextResetPending != "" || got[2] != "follow-up" {
		t.Errorf("replayed history on second successful turn: %t", strings.Contains(got[2], "base-marker"))
	}
}

func newSiblingController(t *testing.T, owner *Service, opts ...Option) (*Service, *SandboxService) {
	t.Helper()
	return newSiblingWithStores(t, owner, sessiontest.Stores(owner.db, owner.repositories), opts...)
}

func newSiblingWithStores(t *testing.T, owner *Service, stores conversationops.SessionStores, opts ...Option) (*Service, *SandboxService) {
	t.Helper()
	original := owner.sbx.(*conversationFixtureResident).SandboxService
	sb := NewSandboxService(sandboxtest.ResidentStores(owner.db), original.Manager(), nil, SandboxOptions{
		MCPEndpoint: func() string { return "http://mcp.local" }, IdleTTL: time.Minute, Max: 1,
		BridgeReady:  func(context.Context, *gateway.Sandbox) error { return nil },
		ModelBinding: sandboxTestModelResolver,
	}, ledgertest.Writer(owner.db))
	s := openFixtureService(stores, sb, owner.agents, opts...)
	s.SetProjects(owner.projects, sb)
	return s, sb
}

func TestRejectOldSubmissionAfterRestart(t *testing.T) {
	owner, row := readySource(t)
	a, _ := newSiblingController(t, owner)
	agent := newRestoreChat(false)
	a.SetChatterForTest(agent)
	root := t.TempDir()
	bucketfiles, err := databasetest.NewBucket(root, 0)
	files := blob.New(bucketfiles)
	if err != nil {
		t.Fatal(err)
	}
	a.SetBlobStore(files)
	var queries atomic.Int32
	observed, proceed, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	release := sync.OnceFunc(func() { close(proceed) })
	defer release()
	// Yield after Submitter.Send has completed ReloadSession on the original chat.
	if err := owner.db.Callback().Query().After("gorm:query").Register("test:pause_submit", func(tx *gorm.DB) {
		if m, ok := tx.Statement.Dest.(*conversationschema.Conversation); ok && m.ID == row.ID && m.Status == sessionstate.Running && queries.Add(1) == 2 {
			close(observed)
			<-proceed
		}
	}); err != nil {
		t.Fatal(err)
	}
	go func() {
		_, err := a.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "old-request", Text: "belongs to the old worker", Images: []blob.PromptImage{{Data: "aGVsbG8=", Name: "note.txt", MimeType: "text/plain"}}})
		done <- err
	}()
	select {
	case <-observed:
	case <-time.After(3 * time.Second):
		t.Fatal("reload not reached")
	}
	if _, err := owner.Close(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Restart(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	current, err := owner.Load(row.ID)
	if err != nil || current.ChatID == row.ChatID {
		t.Fatal("not restarted", err)
	}
	release()
	submitErr := <-done
	if files, err := filepath.Glob(filepath.Join(root, "*", "*", "blob")); err != nil || len(files) > 0 {
		t.Fatal("leaked rejected upload", files, err)
	}
	if q := a.findQueue(row.ID); q != nil {
		waitFor(t, "idle", q.Idle)
	}
	t.Logf("version %d -> %d, stale submission error=%v, model calls=%d", row.ChatVersion, current.ChatVersion, submitErr, len(agent.seen()))
	var conflict *apperr.Error
	if !errors.As(submitErr, &conflict) || conflict.Code != apperr.RequestConflict || len(agent.seen()) != 0 {
		t.Error("the new chat executed the old submission")
	}
}

func TestCancelRejectedReplyAllowsRestart(t *testing.T) {
	s, row := readySource(t)
	agent := newRestoreChat(false)
	s.SetChatterForTest(agent)
	var attempts atomic.Int32
	if err := s.db.Callback().Create().Before("gorm:create").Register("test:observe", func(tx *gorm.DB) {
		if m, ok := tx.Statement.Dest.(*conversationschema.ConversationMessage); ok && m.Role == messageapi.ConversationMessageRoleAssistant {
			attempts.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec("CREATE TRIGGER reject_payload BEFORE INSERT ON conversation_messages WHEN NEW.role='assistant' BEGIN SELECT RAISE(ABORT, 'reply violates a data constraint'); END;").Error; err != nil {
		t.Fatal(err)
	}
	receipt, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "reply-blocked", Text: "wait for reply"})
	if err != nil {
		t.Fatal(err)
	}
	q := s.findQueue(row.ID)
	defer func() {
		if err := s.db.Exec("DROP TRIGGER reject_payload").Error; err != nil {
			t.Error(err)
		}
		waitFor(t, "release worker", q.Idle)
	}()
	waitFor(t, "first reply write", func() bool { return attempts.Load() > 0 || q.Idle() })
	if err := cancelFixtureTurn(t, s, row.ID, row.UserID, receipt.UserMsgID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Close(t.Context(), row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	base := attempts.Load()
	waitFor(t, "three more attempts or retirement", func() bool { return attempts.Load() >= base+3 || q.Idle() })
	states, err := s.TurnStates(t.Context(), row.ID, row.UserID, []string{receipt.UserMsgID})
	if err != nil || states[receipt.UserMsgID] != conversationapi.TurnFailed {
		t.Fatalf("missing terminal failure: %v, %v", states, err)
	}
	_, err = s.Restart(t.Context(), row.ID, row.UserID)
	n, _ := pendingTurnCount(t, s, row.ID)
	t.Logf("after cancel + close: additional retries=%d pending=%d idle=%t restart=%v", attempts.Load()-base, n, q.Idle(), err)
	if n != 0 || err != nil || !q.Idle() || len(agent.seen()) != 1 {
		t.Error("permanent storage error blocks restart even after cancel and close")
	}
}

func TestRetryLostGuestSettlement(t *testing.T) {
	s, row, g := savedGuestOperation(t, gateway.ErrTurnNotAdmitted, "")
	var hits atomic.Int32
	if err := s.db.Callback().Update().Before("gorm:update").Register("test:one_settle_error", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Model.(*conversationschema.ConversationMessage); ok && hits.Add(1) == 1 {
			_ = tx.AddError(errors.New("one transaction rollback during settlement"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	close(g.proceed)
	s.RestoreQueuedTurns()
	waitFor(t, "idle", s.findQueue(row.ID).Idle)
	n, _ := pendingTurnCount(t, s, row.ID)
	state, err := s.TurnStates(t.Context(), row.ID, row.UserID, []string{"request"})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("settlement writes=%d pending=%d state=%s", hits.Load(), n, state["request"])
	if n != 0 || state["request"] != conversationapi.TurnStopped || hits.Load() < 2 {
		t.Error("lost guest remains unfinished but no queue item exists to settle it")
	}
}

func TestRemotePendingBlocksIdleCleanup(t *testing.T) {
	owner, row := readySource(t)
	_, other := newSiblingController(t, owner)
	store, err := databasetest.NewBucket(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	other.SetBackupStore(store)
	t.Cleanup(owner.sbx.(*conversationFixtureResident).commands.Set(func(_ context.Context, cmd string, in io.Reader) ([]byte, error) {
		if strings.Contains(cmd, "node_modules") {
			return []byte("test-archive"), nil
		}
		return nil, nil
	}))
	gate := &handoffPreparationGate{ConversationResidents: owner.sbx, release: make(chan struct{})}
	a := New(owner.db, gate, owner.agents, owner.repositories)
	a.SetProjects(owner.projects, owner.env)
	a.SetChatterForTest(newRestoreChat(false))
	if _, err := a.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "queued", Text: "first task"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "preparing", gate.entered.Load)
	defer func() {
		close(gate.release)
		a.findQueue(row.ID).Cancel(true)
		waitFor(t, "worker exit", a.findQueue(row.ID).Idle)
	}()
	if _, err := a.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "waiting", Text: "second task"}); err != nil {
		t.Fatal(err)
	}
	n, started := pendingTurnCount(t, a, row.ID)
	if n != 2 || started != 1 {
		t.Fatal(n, started)
	}
	result, err := other.CleanupIdle(t.Context(), row.UserID)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := other.Get(row.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("pending=%d started=%d cleanup=%+v sandbox=%s", n, started, result, stored.Status)
	if result.Skipped != 1 || result.Stopped != 0 || stored.Status != sandboxstate.SandboxStatusRunning {
		t.Error("other controller reclaimed a busy sandbox")
	}
}

// Hold back the assistant insert until the other controller has claimed
// the saved result. Neither worker may issue another model operation.
func TestTakeoverRetriesOnlyCompletedReply(t *testing.T) {
	var sent atomic.Int32
	agent, port := sandboxtest.ACPServerFramesOnChat(t, func(_ []byte) { sent.Add(1) },
		map[string]any{"type": "prompt_begin"},
		map[string]any{"type": "session_update", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "reply to save this reply"}}},
		map[string]any{"type": "prompt_done", "stopReason": "end_turn"})
	defer agent.Close()
	owner, row := readySourceAt(t, port)
	defer func() {
		if c := owner.env.SessionClient(row.ID); c != nil {
			c.Close()
		}
	}()
	var writable atomic.Bool
	if err := owner.db.Callback().Create().Before("gorm:create").Register("test:reject_until_takeover", func(tx *gorm.DB) {
		if m, ok := tx.Statement.Dest.(*conversationschema.ConversationMessage); ok && m.Role == messageapi.ConversationMessageRoleAssistant && !writable.Load() {
			_ = tx.AddError(errors.New("reply storage temporarily unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: "checkpoint", Text: "save this reply"})
	if err != nil {
		t.Fatal(err)
	}
	first := owner.findQueue(row.ID)
	defer func() {
		writable.Store(true)
		waitFor(t, "first worker to retire", first.Idle)
	}()
	var originalClaim string
	waitFor(t, "reply checkpoint", func() bool {
		active, ok := first.Active()
		if ok && active.PendingResult != nil {
			originalClaim = active.Claim
			return true
		}
		return false
	})
	leaveAbandonedHead(t, owner, row.ID)
	next, _ := newSiblingController(t, owner)
	next.RestoreQueuedTurns()
	second := next.findQueue(row.ID)
	if second == nil {
		t.Fatal("saved reply was discarded during takeover")
	}
	waitFor(t, "successor claim", func() bool {
		active, ok := second.Active()
		return ok && active.PendingResult != nil && active.Claim != originalClaim
	})
	writable.Store(true)
	waitFor(t, "both workers to finish", func() bool { return second.Idle() && first.Idle() })
	rows, err := next.Messages(row.ID, row.UserID)
	if err != nil || len(rows) != 2 || rows[1].TurnID != receipt.UserMsgID || rows[1].Content != "reply to save this reply" || len(rows[1].Events) == 0 || sent.Load() != 1 {
		t.Fatalf("reply not preserved: messages=%v calls=%v err=%v", rows, sent.Load(), err)
	}
	want := link.TurnDelivery{Op: link.TurnAck, OpID: link.TurnOperation(receipt.UserMsgID), Epoch: 2,
		ChatID: row.ChatID, Generation: "fixture-" + row.ChatID, Position: 3, ReplyID: "reply:" + receipt.UserMsgID}
	if acks := sandboxtest.ObservedTurnACKs(agent); len(acks) != 1 || acks[0] != want {
		t.Fatalf("takeover ACKs = %+v, want only %+v", acks, want)
	}
}

func TestWorkspaceRecoveryLeavesQueuedMessageIntact(t *testing.T) {
	s, row := readySource(t)
	ctx := t.Context()
	pending := s.runtime.PendingStore()
	item := turnqueue.PendingTurn{ID: "queued", Payload: []byte(`{"ID":"queued","Text":"wait"}`)}
	if err := pending.Save(row.ID, []turnqueue.PendingTurn{item}); err != nil {
		t.Fatal(err)
	}
	leases := sandboxrecords.NewRecords(s.db)
	if err := leases.AcquireWorkspace(ctx, row.SandboxID, "peer", true, time.Minute); err != nil {
		t.Fatal(err)
	}
	requireConversationConflict(t, s.RemoveQueued(row.ID, row.UserID, item.ID), conversationcodes.WorkspaceRecovering)
	if rows, err := pending.ReadQueue(ctx, row.ID, true); err != nil || len(rows) != 1 || rows[0].ID != item.ID {
		t.Fatalf("failed edit changed queue: %v %v", rows, err)
	}
	if err := leases.ReleaseWorkspace(ctx, row.SandboxID, "peer"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveQueued(row.ID, row.UserID, item.ID); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceWriterRejectsAdmissionWithoutReceipt(t *testing.T) {
	s, row := readySource(t)
	agent := newRestoreChat(false)
	s.SetChatterForTest(agent)
	ctx := t.Context()
	leases := sandboxrecords.NewRecords(s.db)
	if err := leases.AcquireWorkspace(ctx, row.SandboxID, "other-controller", true, time.Minute); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	bucketobjects, err := databasetest.NewBucket(root, 0)
	objects := blob.New(bucketobjects)
	if err != nil {
		t.Fatal(err)
	}
	s.SetBlobStore(objects)
	input := conversationopsapi.TurnInput{ClientMessageID: "waiting-on-save", Text: "run when ready", Images: []blob.PromptImage{{Data: "YWJj", MimeType: "image/png", Name: "demo.png"}}}
	for range 2 {
		_, err := s.QueueTurn(row.ID, row.UserID, input)
		var conflict *apperr.Error
		if !errors.As(err, &conflict) || conflict.Status != http.StatusConflict || conflict.Code != conversationcodes.WorkspaceRecovering {
			t.Fatalf("expected a conflict during save, got %v", err)
		}
		assertInlineObjects(t, root, 0)
	}
	if err := leases.ReleaseWorkspace(ctx, row.SandboxID, "other-controller"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.QueueTurn(row.ID, row.UserID, input); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resubmitted turn", s.findQueue(row.ID).Idle)
	if calls := agent.seen(); len(calls) != 1 || calls[0] != input.Text {
		t.Fatalf("rejected admission left a receipt: %v", calls)
	}
}
