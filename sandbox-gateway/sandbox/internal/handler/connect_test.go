package handler

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"backend/internal/service"

	"github.com/gorilla/websocket"
)

func TestConnectAndChatRequireCallerAssignedIDs(t *testing.T) {
	for _, body := range []string{`{"op":"connect"}`, `{"op":"connect","params":{"connectId":"nested"}}`} {
		if err := handleConnect("", nil, nil, []byte(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	for _, body := range []string{`{"op":"chat","text":"hi"}`, `{"op":"chat_command","text":"hi","id":"a"}`,
		`{"op":"chat","opId":"` + strings.Repeat("x", 129) + `","text":"hi"}`,
		`{"op":"chat","opId":"a","content":"hi"}`} {
		if _, err := handleChat(nil, []byte(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}

func TestConnectedFramesNameTheConnectTheyAnswer(t *testing.T) {
	installFakeCodex(t)
	t.Setenv("CONFIG_ROOT", t.TempDir())
	t.Setenv("AGENT_PROVIDER", "codex")
	t.Setenv("GRASP_MODEL_CONNECTION", "")
	chats := service.NewChatManager()
	t.Cleanup(chats.Close)
	srv := httptest.NewServer(newChatsEngine(chats))
	t.Cleanup(srv.Close)
	dial := func(query string) *websocket.Conn {
		c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws"+query, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		return c
	}
	connected := func(c *websocket.Conn) map[string]any {
		t.Helper()
		for {
			var f map[string]any
			if err := c.ReadJSON(&f); err != nil {
				t.Fatal(err)
			}
			if f["op"] == "connected" {
				return f
			}
		}
	}

	first := dial("")
	if err := first.WriteJSON(map[string]any{"op": "connect", "connectId": "c-1", "cwd": t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if f := connected(first); f["connectId"] != "c-1" {
		t.Fatalf("reply to the connect: %v", f["connectId"])
	}
	if f := connected(dial("")); f["connectId"] != "" {
		t.Fatalf("state shown to a new socket: %v", f["connectId"])
	}
	// Once the observer sees the connected snapshot, a delayed write from
	// the first socket must not start that missing operation.
	connected(dial("?observeOp=g-missing&epoch=2"))
	if _, err := handleChat(chats.Default(), []byte(`{"op":"chat","opId":"g-missing","epoch":2,"text":"late"}`)); err == nil {
		t.Fatal("recovery snapshot did not close admission for the missing operation")
	}
}
