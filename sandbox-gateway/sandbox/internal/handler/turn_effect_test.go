package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"backend/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

// The native CLI double launches an independent, non-idempotent executable.
// It has no knowledge of Grasp operation IDs or lease ownership.
func installCountingAgent(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("CONFIG_ROOT", dir)
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("AGENT_PROVIDER", "codex")
	t.Setenv("GRASP_MODEL_CONNECTION", "")
	t.Setenv("PATH", dir)
	t.Setenv("EFFECT_FILE", filepath.Join(dir, "effects"))
	effect := "#!/bin/sh\nprintf 'append\\n' >> \"$EFFECT_FILE\"\n"
	command := `    *'"method":"turn/start"'*)
      printf '{"id":%s,"result":{"turn":{"id":"local","status":"inProgress"}}}\n' "$id"
      printf '{"method":"turn/started","params":{"threadId":"fake-thread","turn":{"id":"local"}}}\n'
      printf 'native\n' >> "$EFFECT_FILE"
      append-effect
      printf '{"method":"turn/completed","params":{"threadId":"fake-thread","turn":{"id":"local","status":"completed"}}}\n' ;;
`
	cli := strings.Replace(fakeCodexAppServer, "    *) printf", command+"    *) printf", 1)
	for name, data := range map[string]string{"codex": cli, "append-effect": effect} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return os.Getenv("EFFECT_FILE")
}

func turnWorker(t *testing.T, gen string) string {
	t.Helper()
	return serveTurnWorker(t, gen, service.NewSessionManager("chat"))
}

func serveTurnWorker(t *testing.T, gen string, chats *service.ChatManager) string {
	t.Helper()
	t.Cleanup(chats.Close)
	r := gin.New()
	r.GET("/ws", WebSocket(chats))
	r.GET(link.TurnStartPath, Turn(chats, gen))
	r.GET(link.TurnObservePath, Turn(chats, gen))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func prepareTurnWorker(t *testing.T, base string) {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial(base+"/ws?chat=chat", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err = c.WriteJSON(map[string]any{"op": "connect", "connectId": "prepare", "cwd": t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	for {
		var reply struct{ Op, ConnectID string }
		if err = c.ReadJSON(&reply); err != nil || reply.Op == "error" {
			t.Fatal("agent preparation failed", err)
		}
		if reply.ConnectID == "prepare" {
			return
		}
	}
}

func TestTurnLostReceiptCountsNativeAndTool(t *testing.T) {
	effects := installCountingAgent(t)
	original, blank := turnWorker(t, "one"), turnWorker(t, "two")
	prepareTurnWorker(t, original)
	op := link.TurnOperation("head")
	dial := func(base, path string, epoch int) *websocket.Conn {
		t.Helper()
		url := base + path + "?chat=chat&after=0&operation=" + op + "&epoch=" + strconv.Itoa(epoch)
		c, resp, err := websocket.DefaultDialer.Dial(url, http.Header{"X-Grasp-Generation": {"one"}})
		if base == blank {
			if err == nil || resp == nil || resp.StatusCode != http.StatusConflict {
				t.Fatal("replacement inherited the operation")
			}
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		if path == link.TurnStartPath {
			if err = c.WriteJSON(map[string]any{"op": link.TurnStart, "text": "count", "epoch": epoch, "opId": op}); err != nil {
				t.Fatal(err)
			}
		}
		return c
	}
	// Drop the first response before the controller can use it.
	c := dial(original, link.TurnStartPath, 1)
	if _, _, err := c.NextReader(); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	dial(blank, link.TurnObservePath, 2)
	dial(blank, link.TurnStartPath, 2)
	for _, path := range []string{link.TurnObservePath, link.TurnStartPath} {
		c = dial(original, path, 2)
		expectTurnDone(t, c, op)
		_ = c.Close()
	}
	data, err := os.ReadFile(effects)
	if err != nil || string(data) != "native\nappend\n" {
		t.Fatalf("native and tool calls %q, %v", data, err)
	}
}

func expectTurnDone(t *testing.T, c *websocket.Conn, id string) {
	t.Helper()
	var snapshot struct {
		link.TurnReceipt
		Events []json.RawMessage `json:"eventLog"`
	}
	if err := c.ReadJSON(&snapshot); err != nil || snapshot.Op != link.TurnAccepted || snapshot.Generation != "one" || snapshot.Epoch != 2 || snapshot.OpID != id {
		t.Fatal("missing original worker receipt", err)
	}
	done := func(raw []byte) bool {
		var e struct {
			Op, OpID string
			Data     struct{ Type string }
		}
		return json.Unmarshal(raw, &e) == nil && e.OpID == id && e.Op == "event" && e.Data.Type == "prompt_done"
	}
	for _, e := range snapshot.Events {
		if done(e) {
			return
		}
	}
	for {
		_, raw, err := c.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if done(raw) {
			return
		}
	}
}
