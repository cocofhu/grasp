package session

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

func sameWorkspacePair(t *testing.T, interceptor func(http.ResponseWriter, *http.Request) bool) (*Service, *conversationapi.Session, *conversationapi.Session) {
	t.Helper()
	guest, _ := fakeACPServer(t)
	t.Cleanup(guest.Close)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if interceptor != nil && interceptor(w, r) {
			return
		}
		guest.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	s, a := readySourceAt(t, proxy.Listener.Addr().(*net.TCPAddr).Port)
	created, err := s.Create(t.Context(), a.UserID, conversationopsapi.CreateInput{ProjectID: a.ProjectID, SpaceID: a.SpaceID, RequestID: "second-session", AgentName: a.AgentName})
	if err != nil {
		t.Fatal(err)
	}
	var b *conversationapi.Session
	waitFor(t, "both sessions running", func() bool {
		b, err = s.Load(created.ID)
		return err == nil && b.Status == sessionstate.Running
	})
	if a.ProjectID == "" || a.ProjectID != b.ProjectID || a.SpaceID == "" || a.SpaceID != b.SpaceID || a.WorkDir != b.WorkDir ||
		a.SandboxID == 0 || a.SandboxID != b.SandboxID || a.ChatID == b.ChatID || a.ID == b.ID {
		t.Fatal("expected distinct chats sharing one project, sandbox and workspace")
	}
	if sessions, sandboxes := counts(t, s.db); sessions != 2 || sandboxes != 1 {
		t.Fatalf("sessions=%d sandboxes=%d", sessions, sandboxes)
	}
	t.Cleanup(func() {
		for _, r := range []*conversationapi.Session{a, b} {
			if c := s.env.SessionClient(r.ID); c != nil {
				c.Close()
			}
		}
	})
	return s, a, b
}

func assertSiblingReplies(t *testing.T, s *Service, b *conversationapi.Session, want int) {
	t.Helper()
	waitFor(t, "B completes", s.findQueue(b.ID).Idle)
	rows, err := s.Messages(b.ID, b.UserID)
	if err != nil || len(rows) < 2 {
		t.Fatalf("missing messages: %d err=%v", len(rows), err)
	}
	row := rows[len(rows)-1]
	t.Logf("B messages=%d last status=%s content=%q", len(rows), row.Status, row.Content)
	if len(rows) != 2*want || row.Status != messageapi.ConversationMessageStatusOK || row.Content != "hi" {
		t.Error("session B did not receive all expected replies")
	}
}

func TestClosingChatPreservesSharedSandbox(t *testing.T) {
	s, a, b := sameWorkspacePair(t, nil)
	closed, err := s.Close(t.Context(), a.ID, a.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if closed.Status != sessionstate.Closed || closed.Sandbox == nil ||
		closed.Sandbox.ID != b.SandboxID || closed.Sandbox.Status != sandboxstate.SandboxStatusRunning {
		t.Fatalf("closed chat status %s, shared sandbox %+v", closed.Status, closed.Sandbox)
	}
	if _, err := s.SendWithReferences(b.ID, b.UserID, "after A closed", nil, nil); err != nil {
		t.Fatal(err)
	}
	assertSiblingReplies(t, s, b, 1)
}

func TestSiblingAdmissionDuringSlowClose(t *testing.T) {
	entered, unblock := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(unblock) })
	once := sync.OnceFunc(func() { close(entered) })
	s, a, b := sameWorkspacePair(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodDelete {
			once()
			select {
			case <-unblock:
			case <-r.Context().Done():
			}
		}
		return false
	})
	defer release()
	closed, sent := make(chan error, 1), make(chan error, 1)
	go func() { _, err := s.Close(t.Context(), a.ID, a.UserID); closed <- err }()
	select {
	case <-entered:
	case err := <-closed:
		t.Fatalf("missing delete: %v", err)
	case <-time.After(6 * time.Second):
		t.Fatal("close did not reach the guest")
	}
	go func() { _, err := s.SendWithReferences(b.ID, b.UserID, "plain B", nil, nil); sent <- err }()
	// Require the whole turn, including binding and reply, before letting
	// the unrelated DELETE finish. A timeout only guards against deadlock.
	select {
	case err := <-sent:
		if err != nil {
			t.Fatal(err)
		}
		assertSiblingReplies(t, s, b, 1)
	case <-time.After(5 * time.Second):
		release()
		<-sent
		<-closed
		t.Fatal("unrelated chat waited for remote release")
	}
	release()
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
}

func TestSiblingTurnDoesNotDependOnPendingRelease(t *testing.T) {
	var failed atomic.Int32
	var target atomic.Value
	s, a, b := sameWorkspacePair(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodDelete && r.URL.Path == target.Load() {
			failed.Add(1)
			http.Error(w, "release retry pending", http.StatusServiceUnavailable)
			return true
		}
		return false
	})
	target.Store("/api/chat-bindings/" + a.ChatID)
	// Reproduce a reconciled running sandbox whose old guest release has yet to succeed.
	status := func(st sandboxstate.SandboxStatus) {
		t.Helper()
		if err := s.db.Model(&sandboxschema.Sandbox{}).Where("id = ?", a.SandboxID).Update("status", st).Error; err != nil {
			t.Fatal(err)
		}
	}
	status(sandboxstate.SandboxStatusStopped)
	if _, err := s.Close(t.Context(), a.ID, a.UserID); err != nil {
		t.Fatal(err)
	}
	var pending sandboxschema.Sandbox
	if err := s.db.First(&pending, a.SandboxID).Error; err != nil || len(pending.PendingChatReleases) != 1 || pending.PendingChatReleases[0] != a.ChatID {
		t.Fatalf("no deferred release: err=%v", err)
	}
	status(sandboxstate.SandboxStatusRunning)
	_, err := s.SendWithReferences(b.ID, b.UserID, "B only", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSiblingReplies(t, s, b, 1)
	if failed.Load() != 0 {
		t.Fatal("B tried to clean up a sibling")
	}
	pending = sandboxschema.Sandbox{}
	if err := s.db.First(&pending, a.SandboxID).Error; err != nil || len(pending.PendingChatReleases) != 1 || pending.PendingChatReleases[0] != a.ChatID {
		t.Fatal("lost pending release while running B")
	}
}

type gatedSessionPair struct {
	sandboxops.ProjectRuntime
	heldA, heldB, releaseB chan struct{}
	a, b                   string
	holdA, holdB           atomic.Bool
}

func (p *gatedSessionPair) RunChat(ctx context.Context, r conversationapi.ChatBinding, text string, imgs []blob.PromptImage, exec *messageapi.ChatExecution, on func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	switch r.ID {
	case p.a:
		if p.holdA.CompareAndSwap(false, true) {
			close(p.heldA)
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(10 * time.Second):
				return nil, nil, errors.New("A was not cancelled")
			}
		}
	case p.b:
		if p.holdB.CompareAndSwap(false, true) {
			close(p.heldB)
			select {
			case <-p.releaseB:
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
	}
	return p.ProjectRuntime.RunChat(ctx, r, text, imgs, exec, on)
}

// Hold both first turns and queue a second turn on B. The caller chooses
// how to stop A and when B may finish its first turn.
func holdSiblingTurns(t *testing.T, s *Service, a, b *conversationapi.Session) func() {
	t.Helper()
	p := &gatedSessionPair{ProjectRuntime: s.env, a: a.ID, b: b.ID, heldA: make(chan struct{}), heldB: make(chan struct{}), releaseB: make(chan struct{})}
	s.SetProjects(s.projects, p)
	release := sync.OnceFunc(func() { close(p.releaseB) })
	t.Cleanup(release)
	for _, row := range []*conversationapi.Session{a, b} {
		if _, err := s.SendWithReferences(row.ID, row.UserID, "first-"+row.ID, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, started := range []chan struct{}{p.heldA, p.heldB} {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("two sessions not running concurrently")
		}
	}
	if _, err := s.SendWithReferences(b.ID, b.UserID, "second-B", nil, nil); err != nil {
		t.Fatal(err)
	}
	return release
}

func interruptFirstSession(t *testing.T, s *Service, a *conversationapi.Session, action string) {
	t.Helper()
	var err error
	if action == "cancel" {
		err = cancelFixtureTurn(t, s, a.ID, a.UserID, fixtureTurnID(t, s, a.ID))
	} else {
		_, err = s.Close(t.Context(), a.ID, a.UserID)
	}
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "A stops", s.findQueue(a.ID).Idle)
	if action == "close-and-restart" {
		if _, err = s.Restart(t.Context(), a.ID, a.UserID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIndependentTurnsInOneWorkspace(t *testing.T) {
	for _, action := range []string{"cancel", "close", "close-and-restart"} {
		t.Run(action, func(t *testing.T) {
			s, a, b := sameWorkspacePair(t, nil)
			release := holdSiblingTurns(t, s, a, b)
			interruptFirstSession(t, s, a, action)
			current, err := s.Load(b.ID)
			if err != nil || current.Status != sessionstate.Running || current.ChatID != b.ChatID ||
				current.ChatVersion != b.ChatVersion || current.ContextID != b.ContextID {
				t.Fatal("B's binding changed", err)
			}
			total, active := pendingTurnCount(t, s, b.ID)
			if total != 2 || active != 1 {
				t.Fatalf("B's queue changed: pending=%d active=%d", total, active)
			}
			release()
			assertSiblingReplies(t, s, b, 2)
			rows, err := s.Messages(b.ID, b.UserID)
			if err != nil || len(rows) != 4 || rows[0].Content != "first-"+b.ID || rows[1].Status != messageapi.ConversationMessageStatusOK || rows[2].Content != "second-B" {
				t.Fatal("crossed histories or invalid order")
			}
		})
	}
}

type gatedSessionReferences struct {
	chatref.ReferenceService
	entered, release chan struct{}
}

func (g gatedSessionReferences) Prepare(_ context.Context, _ chatref.ReferenceScope, _ []chatref.ReferenceInput) ([]chatref.Reference, error) {
	close(g.entered)
	<-g.release
	return nil, nil
}

// No guest lock is held during a lookup. Closing and restarting the original
// session during that lookup must invalidate the old submission.
func TestSiblingAdmissionDuringReferenceLookup(t *testing.T) {
	s, a, b := sameWorkspacePair(t, nil)
	g := gatedSessionReferences{chatref.Unavailable(), make(chan struct{}), make(chan struct{})}
	s.References.UseReferences(g)
	release := sync.OnceFunc(func() { close(g.release) })
	defer release()
	old, other := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := s.SendWithReferences(a.ID, a.UserID, "old request", nil, []chatref.ReferenceInput{{Kind: "github", Target: "example/project#1"}})
		old <- err
	}()
	select {
	case <-g.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("missing lookup")
	}
	go func() {
		_, err := s.SendWithReferences(b.ID, b.UserID, "plain B", nil, nil)
		other <- err
	}()
	select {
	case err := <-other:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		release()
		<-old
		<-other
		t.Fatal("B admission waited for A's reference lookup")
	}
	assertSiblingReplies(t, s, b, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := s.Close(ctx, a.ID, a.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restart(ctx, a.ID, a.UserID); err != nil {
		t.Fatal(err)
	}
	release()
	if err := <-old; err == nil {
		t.Fatal("old request entered the replacement chat")
	}
	if pending, _ := pendingTurnCount(t, s, a.ID); pending != 0 {
		t.Fatal("stale request left queued work")
	}
	if msgs, err := s.Messages(a.ID, a.UserID); err != nil || len(msgs) != 0 {
		t.Fatal("stale request created messages", err)
	}
}
