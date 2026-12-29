package service

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/gorilla/websocket"
)

func TestRuntimeActivityAcrossChats(t *testing.T) {
	m := NewChatManager()
	if busy, reason := m.RuntimeActivity(); busy || reason != "" {
		t.Fatalf("fresh manager busy=%v reason=%q", busy, reason)
	}
	other, err := m.Create("", "")
	if err != nil {
		t.Fatal(err)
	}

	other.queueMu.Lock()
	other.promptQueue = append(other.promptQueue, queuedPrompt{})
	other.queueMu.Unlock()
	if busy, reason := m.RuntimeActivity(); !busy || reason != "queue:"+other.ID() {
		t.Fatalf("queue: busy=%v reason=%q", busy, reason)
	}
	other.queueMu.Lock()
	other.promptQueue = nil
	other.queueMu.Unlock()

	def := m.Default()
	def.turnMu.Lock()
	def.activeTurn = &promptTurn{}
	def.turnMu.Unlock()
	if busy, reason := m.RuntimeActivity(); !busy || reason != "turn:"+DefaultChatID {
		t.Fatalf("turn: busy=%v reason=%q", busy, reason)
	}
	def.turnMu.Lock()
	def.activeTurn = nil
	def.turnMu.Unlock()
	if busy, _ := m.RuntimeActivity(); busy {
		t.Fatal("idle again should not be busy")
	}
}

func TestRuntimeActivityIgnoresObserversButProtectsWork(t *testing.T) {
	m := NewChatManager()
	b := m.Default()
	b.mu.Lock()
	b.clients[&websocket.Conn{}] = &wsClient{}
	b.mu.Unlock()
	if busy, reason := m.RuntimeActivity(); busy {
		t.Fatalf("idle observer prevented suspension: %s", reason)
	}
	b.queueMu.Lock()
	b.promptQueue = append(b.promptQueue, queuedPrompt{})
	b.queueMu.Unlock()
	if busy, _ := m.RuntimeActivity(); !busy {
		t.Fatal("queued work was idle")
	}
	b.queueMu.Lock()
	b.promptQueue = nil
	b.queueMu.Unlock()
	b.turnMu.Lock()
	b.activeTurn = &promptTurn{}
	b.turnMu.Unlock()
	if busy, _ := m.RuntimeActivity(); !busy {
		t.Fatal("active turn was idle")
	}
}

func TestWorkerReleaseProtectsTransitionsAndOutstandingWork(t *testing.T) {
	m := NewSessionManager("managed")
	b := m.Default()
	check := func(reason string) {
		t.Helper()
		if got := m.WorkerReleasable(); got != (reason == "") {
			t.Fatalf("releasable = %v, hold reason = %q", got, reason)
		}
	}
	check("")
	b.ensureMu.Lock()
	check("connecting")
	b.ensureMu.Unlock()
	b.enqueueMu.Lock()
	check("admitting a prompt")
	b.enqueueMu.Unlock()
	b.pendingRebuild = &openSpec{resumeID: "native"}
	check("rebuilding")
	b.pendingRebuild = nil
	b.reviving = true
	check("reviving")
	b.reviving = false
	b.activeTurn = &promptTurn{}
	check("running")
	b.activeTurn = nil
	b.evLog.pending = 1
	check("awaiting delivery")
	b.evLog.pending = 0
	b.permWait["ask"] = make(chan string)
	check("awaiting permission")
	delete(b.permWait, "ask")
	b.promptQueue = []queuedPrompt{{}}
	check("queued")
	b.promptQueue = nil
	b.lostSession.Store("lost")
	check("pending session reset")
	b.lostSession.Store("")
	b.compactPreamble = "summary"
	check("pending excerpt")
	b.compactPreamble = ""
	check("")
}

// No prompt, subscriber or queued turn can mask a missed permission request.
func TestRuntimeActivityPendingPermissions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := NewChatManager()
		other, err := m.Create("", "")
		if err != nil {
			t.Fatal(err)
		}
		start := func(b *Bridge) func(string) {
			b.autoPermission = false
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			var got string
			var err error
			go func() {
				defer close(done)
				got, err = b.permissionChooser(ctx, []byte("7"), nil)
			}()
			synctest.Wait()
			if len(b.permWait) != 1 {
				t.Fatal("permission request did not reach the chooser")
			}
			return func(choice string) {
				t.Helper()
				defer cancel()
				if choice == "" {
					cancel()
				} else if err := b.ResolvePermission("7", choice); err != nil {
					t.Fatal(err)
				}
				<-done
				if got != choice || err != ctx.Err() || len(b.permWait) != 0 {
					t.Fatalf("choice=%q err=%v pending=%d", got, err, len(b.permWait))
				}
			}
		}
		check := func(reason string) {
			t.Helper()
			if busy, got := m.RuntimeActivity(); busy != (reason != "") || got != reason {
				t.Errorf("activity = %v %q, want %q", busy, got, reason)
			}
		}
		allow := start(m.Default())
		check("turn:" + DefaultChatID)
		deny := start(other)
		allow("allow_once")
		check("turn:" + other.ID())
		deny("reject_once")
		check("")
		cancel := start(other)
		check("turn:" + other.ID())
		cancel("")
		check("")
	})
}

// Pause at the point where the pointer is assembled, after Prompt returned.
type savingSession struct {
	*lifeSess
	writing, resume chan struct{}
}

func (s *savingSession) CWD() string {
	close(s.writing)
	<-s.resume
	return s.cwd
}

func TestRuntimeActivityUntilSessionPointerCommit(t *testing.T) {
	m := NewChatManager()
	b := m.Default()
	b.agentProvider = &lifeAgent{}
	path := filepath.Join(t.TempDir(), "session.json")
	b.PersistSession(path)
	session := &savingSession{
		lifeSess: &lifeSess{
			stubSess: stubSess{id: "native"}, cwd: t.TempDir(), resume: true,
			started: make(chan string, 1), release: make(chan struct{}), onEvent: func(json.RawMessage) {},
		},
		writing: make(chan struct{}), resume: make(chan struct{}),
	}
	close(session.release)
	b.sess, b.turnIdle, b.turnMax = session, 0, 0
	b.sessThaw, b.sessConfig = thawCount(), configStamp(session)
	th := &promptTurn{}
	b.activeTurn = th
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.executePrompt(session, t.Context(), queuedPrompt{Text: "write"}, th, nil)
	}()
	<-session.writing
	busy, _ := m.RuntimeActivity()
	close(session.resume)
	<-done
	if !busy {
		t.Error("suspended before persisting the native session")
	}
	awaitPointer(t, path)
	if busy, reason := m.RuntimeActivity(); busy {
		t.Fatalf("still busy after the atomic write: %s", reason)
	}
}
