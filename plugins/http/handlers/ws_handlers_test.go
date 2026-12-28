package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"

	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// wsURL converts an http(s) test-server URL + path into a ws:// dial URL.
func wsURL(base, path string) string {
	return "ws" + strings.TrimPrefix(base, "http") + path
}

func TestSandboxTerminalWS(t *testing.T) {
	h := newHarness(t)
	h.db.Create(&sandboxschema.Sandbox{Name: "grasp-sb-tw", ProjectID: "terminal", ProjectOwner: "admin", Status: "stopped"})
	var row sandboxschema.Sandbox
	h.db.Where("name = ?", "grasp-sb-tw").First(&row)

	srv := httptest.NewServer(h.r)
	defer srv.Close()

	c, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/api/sandboxes/"+uintToStr(row.ID)+"/terminal"), h.wsHeader())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	// OpenTerminal fails (container not running) -> error frame then close.
	_, msg, err := c.ReadMessage()
	if err != nil || !strings.Contains(string(msg), "error") {
		t.Fatalf("terminal error frame: %v %s", err, msg)
	}
}

func TestSandboxTerminalWorkspace(t *testing.T) {
	h := newHarness(t)
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("task-terminal"), ProjectID: "shop", ProjectOwner: "admin", Status: "running", Token: "terminal-test"}
	seedM4HTTPRows(t, h, &sb)
	h.fg.Seed(sb.Name)
	h.fg.ServeSSH(t, sb.Name, &ssh.ServerConfig{NoClientAuth: true})
	srv := httptest.NewServer(h.r)
	defer srv.Close()
	endpoint := "/api/sandboxes/" + uintToStr(sb.ID) + "/terminal?sessionId="
	for _, tc := range []struct{ id, parent, location, want string }{
		{"main", "", ".grasp-spaces/task", "/root/workspace/.grasp-spaces/task"},
		{"side", "main", ".grasp-spaces/task", "/root/workspace/.grasp-spaces/task"},
		{"other", "", ".grasp-spaces/copy", "/root/workspace/.grasp-spaces/copy"},
		{"baseline", "", ".", "/root/source"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			seedM4HTTPRows(t, h, &conversationschema.Conversation{
				ID: tc.id, UserID: "admin", ProjectID: sb.ProjectID, SandboxID: sb.ID,
				SourceSessionID: tc.parent, WorkDir: tc.location,
			})
			conn, resp, err := websocket.DefaultDialer.DialContext(t.Context(), wsURL(srv.URL, endpoint+tc.id), h.wsHeader())
			if err != nil {
				t.Fatalf("opening terminal: %v %v", resp, err)
			}
			defer func() { _ = conn.Close() }()
			if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			// The guest SSH fixture echoes the command requested by the server.
			kind, data, err := conn.ReadMessage()
			if err != nil || kind != websocket.BinaryMessage || !strings.Contains(string(data), "'-C' '"+tc.want+"'") {
				t.Fatalf("terminal for %s: %q %v", tc.id, data, err)
			}
		})
	}
	seedM4HTTPRows(t, h,
		&conversationschema.Conversation{ID: "foreign", UserID: "bob", SandboxID: sb.ID, WorkDir: "."},
		&conversationschema.Conversation{ID: "mismatch", UserID: "admin", SandboxID: sb.ID + 1, WorkDir: "."},
		&conversationschema.Conversation{ID: "removed", UserID: "admin", SandboxID: sb.ID, WorkDir: ".", WorkspaceDeleted: true},
	)
	for _, id := range []string{"foreign", "mismatch", "removed", "missing"} {
		if res := h.do(http.MethodGet, endpoint+id, nil); res.Code != http.StatusNotFound {
			t.Errorf("terminal for %s responded with %d", id, res.Code)
		}
	}
}
