package mcp

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
)

type peerSSEWriter struct {
	*httptest.ResponseRecorder
	flushed chan struct{}
}

func (w *peerSSEWriter) Flush() {
	w.ResponseRecorder.Flush()
	select {
	case w.flushed <- struct{}{}:
	default:
	}
}

func TestPeerToolNotification(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := newToolHost(&memStore{}), newToolHost(&memStore{})
		var shared atomic.Pointer[grantsapi.AgentCapabilities]
		shared.Store(&grantsapi.AgentCapabilities{})
		for _, h := range []*Host{a, b} {
			h.SetConversationHistoryProvider(&conversationHistoryFake{})
			if err := h.SetSessionSource(func(string) (*grantsapi.AgentCapabilities, bool) { return shared.Load(), true }); err != nil {
				t.Fatal(err)
			}
		}
		list := func() bool {
			for _, entry := range b.listedTools("con") {
				if entry["name"] == "get_history" {
					return true
				}
			}
			return false
		}
		if list() {
			t.Fatal("expected empty list")
		}
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		out := &peerSSEWriter{httptest.NewRecorder(), make(chan struct{}, 1)}
		done := make(chan struct{})
		sid := b.newToolSession("con")
		go func() {
			defer close(done)
			b.serveToolStream(out, httptest.NewRequestWithContext(ctx, "GET", "/mcp", nil), "con", sid)
		}()
		select {
		case <-out.flushed:
		case <-time.After(time.Second):
			t.Fatal("stream not established")
		}
		shared.Store(capsHistory)
		a.SetActiveSession("con", capsHistory)
		if !list() {
			t.Fatal("no tool visible")
		}
		select {
		case <-out.flushed:
		case <-time.After(23 * time.Second):
		}
		stop()
		<-done
		if !hasPeerChange(out.ResponseRecorder) {
			t.Errorf("tools/list changed, but peer sent only %q", out.Body.String())
		}
	})
}

func hasPeerChange(w *httptest.ResponseRecorder) bool {
	return strings.Contains(w.Body.String(), "notifications/tools/list_changed")
}
