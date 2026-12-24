package session

import (
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// A suspended guest retains exactly one worker slot across controller restarts.
type singleSlotGuest struct {
	mu       sync.Mutex
	occupied string
	released []string
	failOnce bool
}

func (g *singleSlotGuest) serve(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := strings.CutPrefix(r.URL.Path, "/api/chat-bindings/"); ok {
			g.mu.Lock()
			defer g.mu.Unlock()
			switch r.Method {
			case http.MethodPut:
				if g.occupied != "" && g.occupied != id {
					w.WriteHeader(http.StatusConflict)
					return
				}
				g.occupied = id
			case http.MethodDelete:
				g.released = append(g.released, id)
				if g.occupied == id {
					g.occupied = ""
				}
				if g.failOnce {
					g.failOnce = false
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func TestClosePausedChatReleasesOldWorkerBeforeRebind(t *testing.T) {
	for _, retry := range []bool{false, true} {
		name := "restart"
		if retry {
			name = "lost acknowledgement"
		}
		t.Run(name, func(t *testing.T) { checkPausedChatRelease(t, retry) })
	}
}

func checkPausedChatRelease(t *testing.T, retry bool) {
	t.Helper()
	ctx := t.Context()
	guest := &singleSlotGuest{failOnce: retry}
	acp, _ := sandboxtest.ACPServerFramesOnChat(t, nil, map[string]any{"type": "prompt_done", "stopReason": "end_turn"})
	defer acp.Close()
	bridge := httptest.NewServer(guest.serve(acp.Config.Handler))
	defer bridge.Close()
	s, sb, fg, _ := newConversationFixture(t, bridge.Listener.Addr().(*net.TCPAddr).Port, 1)
	fg.Driver = gateway.DriverE2B
	view, err := s.Create(ctx, "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, s, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	id := view.ID
	waitFor(t, "ready", func() bool { row, e := s.Load(id); return e == nil && row.Status == sessionstate.Running })
	send := func(controller *Service, text string) {
		t.Helper()
		if _, err := controller.QueueTurn(id, "alice", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: text}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "drain", controller.findQueue(id).Idle)
		rows, err := controller.Messages(id, "alice")
		if err != nil || len(rows) == 0 || rows[len(rows)-1].Status != messageapi.ConversationMessageStatusOK {
			t.Fatalf("prompt %s failed: %v messages=%+v", text, err, rows)
		}
	}
	send(s, "before")
	row, err := s.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := sb.Stop(ctx, row.SandboxID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Close(ctx, id, "alice"); err != nil {
		t.Fatal(err)
	}
	if paused, err := sb.Get(row.SandboxID); err != nil || paused.Status != sandboxstate.SandboxStatusStopped {
		t.Fatalf("close woke guest: %v", err)
	}
	guest.mu.Lock()
	retained := guest.occupied == row.ChatID && len(guest.released) == 0
	guest.mu.Unlock()
	if !retained {
		t.Fatal("attempted to contact the paused runtime")
	}
	peer, other := newSiblingController(t, s)
	if _, err := peer.Restart(ctx, id, "alice"); err != nil {
		t.Fatal(err)
	}
	expected := []string{row.ChatID}
	if retry {
		if _, _, err := other.EnsureRunning(ctx, row.SandboxID); err == nil {
			t.Fatal("published ready before confirming old worker release")
		}
		expected = append(expected, row.ChatID)
	}
	send(peer, "after")
	current, err := peer.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	guest.mu.Lock()
	defer guest.mu.Unlock()
	if current.ChatID == row.ChatID || guest.occupied != current.ChatID || !slices.Equal(guest.released, expected) {
		t.Fatalf("slot=%s released=%v want %v", guest.occupied, guest.released, expected)
	}
}
