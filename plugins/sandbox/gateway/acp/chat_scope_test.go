package acp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Model reads must stay bound to the selected conversation.
func TestScopedChatBindsAndSignsOnlyItsOwnSettings(t *testing.T) {
	const id = "review-2"
	srv := scopedChatServer(t, id)
	defer srv.Close()
	host, port := splitTestHost(t, srv.URL)
	ctx := WithChatID(t.Context(), id)
	client := NewACPClient(host, port).WithPassword(testBridgePassword).WithChatID(id)
	if err := client.BindChat(ctx, []byte(`{"cwd":"/workspace"}`)); err != nil || client.chatGeneration != "new" {
		t.Fatalf("bind %v", err)
	}
	if got, err := GetChatModelSettings(ctx, host, port, testBridgePassword); err != nil || got.Selected != "model-a" {
		t.Fatalf("get model %v %v", got, err)
	}
	if _, err := GetChatModelSettings(t.Context(), host, port, testBridgePassword); err == nil {
		t.Fatal("unbound model read")
	}
	if err := client.ReleaseChat(ctx); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "default", "../other", "a/b", "a&chat=b", strings.Repeat("a", 97)} {
		if err := client.WithChatID(bad).ReleaseChat(ctx); err == nil {
			t.Errorf("released invalid ID %q", bad)
		}
	}
}

func scopedChatServer(t *testing.T, id string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	handleTestLogin(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		payload, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		h := http.Header{}
		signChat(h, testBridgePassword, r.Method, r.URL.RequestURI(), payload)
		if h.Get("X-Grasp-Chat") != r.Header.Get("X-Grasp-Chat") {
			t.Error("missing or invalid request signature")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path == "/api/chat-bindings/"+id {
			if r.Method == http.MethodPut {
				w.Header().Set("X-Grasp-Generation", "new")
			} else if r.Method != http.MethodDelete {
				t.Errorf("binding method %s", r.Method)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Query().Get("chat") != id {
			t.Errorf("misrouted %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.URL.Path {
		case "/api/models":
			_, _ = io.WriteString(w, `{"selected":"model-a","reasoningEffort":"medium"}`)
		default:
			t.Errorf("unexpected URL %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	return httptest.NewServer(mux)
}

func TestScopedChatRejectsStaleOrMissingBinding(t *testing.T) {
	mux := http.NewServeMux()
	handleTestLogin(mux)
	mux.HandleFunc("/api/chat-bindings/missing", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("/api/chat-bindings/stale", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusConflict) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	host, port := splitTestHost(t, srv.URL)
	c := NewACPClient(host, port).WithPassword(testBridgePassword)
	if err := c.WithChatID("missing").BindChat(t.Context(), nil); err == nil {
		t.Fatal("bound without generation")
	}
	var conflict *ChatHTTPError
	if err := c.WithChatID("stale").BindChat(t.Context(), nil); !errors.As(err, &conflict) || conflict.StatusCode != http.StatusConflict {
		t.Fatalf("missing conflict %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.RestartChatContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled restart %v", err)
	}
	if err := c.RestartAgent(t.Context()); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("unbound restart %v", err)
	}
	if c.cancelTurnAndWait("missing", time.Second, nil) {
		t.Fatal("unbound client acknowledged cancel")
	}
}

func TestScopedContextResetAndOpCancellation(t *testing.T) {
	h, p := wsServer(t, func(conn *websocket.Conn, op string, msg map[string]any) {
		switch op {
		case "connect":
			_ = conn.WriteJSON(connectedFrame(msg, "before"))
		case "restart_agent":
			if msg["preserveHistory"] != true {
				t.Error("reset cleared event log")
			}
			_ = conn.WriteJSON(connectedFrame(msg, "after"))
		case "cancel":
			_ = conn.WriteJSON(map[string]any{"op": "cancel_ack", "opId": "other", "status": "removed"})
			_ = conn.WriteJSON(map[string]any{"op": "cancel_ack", "opId": msg["opId"], "status": "removed"})
		case "chat_command":
			t.Error("a user prompt must not enter the sandbox console command handler")
			_ = conn.WriteJSON(tagged(doneFrame(), msg["opId"].(string)))
		case "chat":
			if msg["text"] != "/clear" {
				t.Errorf("changed prompt: %v", msg["text"])
			}
			_ = conn.WriteJSON(tagged(doneFrame(), msg["opId"].(string)))
		}
	})
	c := connectAndClient(t, h, p)
	if err := c.RestartChatContext(t.Context()); err != nil || c.SessionID() != "after" {
		t.Fatalf("reset %v", err)
	}
	if !c.cancelTurnAndWait("mine", 5*time.Second, nil) {
		t.Fatal("missing acknowledgement")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := c.ChatStructured(ctx, "/clear", nil); err != nil {
		t.Fatal(err)
	}
}
