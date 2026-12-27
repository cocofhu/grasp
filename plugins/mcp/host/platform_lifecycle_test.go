package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

func TestPlatformDispatchUsesBoundOperation(t *testing.T) {
	type operationKey struct{}
	h := NewTransport()
	token := NewToken()
	caps := &grantsapi.AgentCapabilities{Tools: []string{"get_history"}}
	if h.PlatformTools(caps) != nil {
		t.Fatal("catalog available before installation")
	}
	calls := 0
	inputs := h.ToolInputs()
	inputs.Conversation.GetHistory = func(ctx context.Context, call toolapi.Invocation) (string, bool) {
		calls++
		if ctx.Value(operationKey{}) != "turn" || call.SessionID != "chat" || call.Token != token || call.Restricted {
			t.Error("provider lost the authorized operation")
		}
		return "authorized history", false
	}
	if err := h.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	if tools := h.PlatformTools(caps); len(tools) != 1 || tools[0]["name"] != "get_history" || h.PlatformTools(nil) != nil {
		t.Fatal("unexpected discovery scope")
	}
	if err := h.BindPlatform(func(ctx context.Context, id, bearer string) (context.Context, *grantsapi.AgentCapabilities, error) {
		if id != "chat" || bearer != token {
			return ctx, nil, ErrUnauthorized
		}
		return context.WithValue(ctx, operationKey{}, "turn"), caps, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.RequireTool(t.Context(), "chat", token, "get_history"); err != nil {
		t.Fatal(err)
	}
	if text, failed := h.runTool(t.Context(), "chat", token, "get_history", nil); failed || text != "authorized history" {
		t.Fatal("authorized call did not reach provider")
	}
	h.SetActiveSession("chat", capsHistory)
	caps = capsPlain
	if _, failed := h.runTool(t.Context(), "chat", token, "get_history", nil); !failed || calls != 1 {
		t.Fatal("cached conversation tools widened the current grant")
	}
	if !errors.Is(h.RequireTool(t.Context(), "chat", token, "get_history"), ErrUnauthorized) {
		t.Fatal("revoked tool remained authorized")
	}
}

func TestPlatformDiscoveryRechecksAfterHTTPAdmission(t *testing.T) {
	h := newToolHost(nil)
	token := NewToken()
	checks := 0
	if err := h.BindPlatform(func(ctx context.Context, id, bearer string) (context.Context, *grantsapi.AgentCapabilities, error) {
		checks++
		if checks == 1 && id == "chat" && bearer == token {
			return ctx, capsHistory, nil
		}
		return ctx, nil, ErrUnauthorized
	}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	h.ServeSessionHTTP(w, req, "chat", token)
	if w.Code != http.StatusUnauthorized || w.Body.Len() != 0 || checks != 2 {
		t.Fatal("grant retired during discovery exposed the tool list")
	}
}

// A grant can end while the chat stays live. Stop its subscription before
// writing another heartbeat, and keep the session until the owner retires it.
func TestPlatformStreamRevocation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newToolHost(nil)
		h.Start()
		defer h.Stop()
		var retired atomic.Bool
		live := true
		token := NewToken()
		if err := h.SetSessionSource(func(id string) (*grantsapi.AgentCapabilities, bool) {
			return capsHistory, live && id == "chat"
		}); err != nil {
			t.Fatal(err)
		}
		if err := h.BindPlatform(func(ctx context.Context, id, bearer string) (context.Context, *grantsapi.AgentCapabilities, error) {
			if !retired.Load() && id == "chat" && bearer == token {
				return ctx, capsHistory, nil
			}
			return ctx, nil, ErrUnauthorized
		}); err != nil {
			t.Fatal(err)
		}
		sid := h.newToolSession("chat")
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/mcp", nil)
		r.Header.Set(mcpSessionHeader, sid)
		r.Header.Set("Accept", "text/event-stream")
		w := httptest.NewRecorder()
		go h.ServeSessionHTTP(w, r, "chat", token)
		synctest.Wait()
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if w.Code != http.StatusOK || w.Body.String() != ": keepalive\n\n" {
			t.Fatal("missing live heartbeat")
		}
		retired.Store(true)
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if w.Body.String() != ": keepalive\n\n" || h.toolSessions["chat"][sid].stream != nil {
			t.Fatal("retired turn retained a subscription")
		}
		h.ReleaseSession("chat", "turn ended")
		if !h.hasToolSession("chat", sid) {
			t.Fatal("live chat lost its session")
		}
		live = false
		h.ReleaseSession("chat", "chat ended")
		if h.hasToolSession("chat", sid) {
			t.Fatal("ended chat retained its session")
		}
	})
}
