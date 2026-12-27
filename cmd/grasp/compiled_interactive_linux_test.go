package main

import (
	"crypto/rand"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

type interactiveSession struct {
	id          uint
	dir, marker string
	rows, cols  int
	ide, term   *websocket.Conn
}

// Use the compiled HTTP routes, real project authorization and the SSH
// handshake in both private Runner roots. The parent owns the WSS sockets.
func TestCompiledInteractiveHandoff(t *testing.T) {
	if os.Getenv("TEST_RUN_0") == "" || os.Getenv("TEST_POSTGRES_DSN") == "" {
		t.Skip("run test-runner-registration.sh")
	}
	access, guests := interactiveInstallation(t)
	other := sandboxAccess{access.sandboxTestServer, access.login(t, "bob")}
	for _, g := range guests {
		other.get(t, g.editorPath(), http.StatusNotFound)
		other.get(t, g.terminalPath(), http.StatusNotFound)
		g.enter(t, access)
		g.edit(t, g.marker)
		g.check(t, access, "before")
	}
	for i, g := range guests {
		switchInteractiveOwner(t, i)
		g.disconnected(t)
		neighbor := guests[1-i]
		neighbor.check(t, access, "neighbor")
		g.enter(t, access)
		g.check(t, access, "after")
	}
	for i, g := range guests {
		g.check(t, access, "final")
		_ = g.ide.Close()
		g.resize(t, g.rows+1, g.cols+1)
		_ = g.term.Close()
		waitSSHWorkers(t, g.dir, 0)
		t.Logf("guest %d: editor and PTY matched after reconnect, size %d x %d, workers=0", i, g.rows, g.cols)
	}
}

func interactiveInstallation(t *testing.T) (sandboxAccess, []*interactiveSession) {
	t.Helper()
	cfg := compiledIntegrationConfig(t)
	client, err := gateway.NewConfiguredGatewayClient(config.SandboxConfig{Pools: []config.PoolConfig{{ID: "local", ControlURL: os.Getenv("TEST_RUNNER_CONTROL"), APIKey: os.Getenv("TEST_POOL_KEY")}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	core := openPreviewInstallation(t, cfg)
	_, access := openSSHSandbox(t, core, cfg, &sshTestGuest{client, os.Getenv("TEST_GUEST_0")})
	second := sandboxschema.Sandbox{ProjectID: "second", ProjectOwner: "alice", Name: os.Getenv("TEST_GUEST_1"), Status: access.sandbox.Status, Token: "project-token", SupportsIDE: true, SupportsACP: true}
	if err := core.Storage.DB.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	var guests []*interactiveSession
	for i, id := range []uint{access.sandbox.ID, second.ID} {
		dir := os.Getenv(fmt.Sprintf("TEST_RUN_%d", i))
		prepareSSHGuest(t, dir, cfg.Sandbox.SSHKeyPath)
		guests = append(guests, &interactiveSession{id: id, dir: dir, marker: rand.Text(), rows: 52 + i, cols: 142 + i})
	}
	return access, guests
}

func switchInteractiveOwner(t *testing.T, i int) {
	t.Helper()
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Get(fmt.Sprintf("%s/handoff/%d", os.Getenv("TEST_RUNNER_CONTROL"), i))
	if err != nil {
		t.Fatal(err)
	}
	defer closePreviewTestResource(t, resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatal("handoff failed", resp.Status)
	}
}

func (g *interactiveSession) editorPath() string { return fmt.Sprintf("/sandbox/%d/marker", g.id) }
func (g *interactiveSession) terminalPath() string {
	return fmt.Sprintf("/api/sandboxes/%d/terminal", g.id)
}

func (g *interactiveSession) enter(t *testing.T, s sandboxAccess) {
	t.Helper()
	open := func(path string) *websocket.Conn {
		header := http.Header{"Origin": {s.server.URL}, "Cookie": {s.cookie}}
		ws, resp, err := websocket.DefaultDialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(s.server.URL, "http")+path, header)
		if resp != nil {
			defer closePreviewTestResource(t, resp.Body)
		}
		if err != nil {
			t.Fatal("open", path, err)
		}
		t.Cleanup(func() { _ = ws.Close() })
		return ws
	}
	g.ide, g.term = open(g.editorPath()), open(g.terminalPath())
	g.resize(t, 40, 120)
	waitSSHWorkers(t, g.dir, 1)
}

func (g *interactiveSession) edit(t *testing.T, body string) {
	t.Helper()
	if err := g.ide.WriteMessage(websocket.BinaryMessage, []byte(body)); err != nil {
		t.Fatal(err)
	}
	checkInteractiveBytes(t, g.ide, g.marker)
}

func (g *interactiveSession) check(t *testing.T, s sandboxAccess, phase string) {
	t.Helper()
	g.edit(t, "")
	if data := s.get(t, g.editorPath(), http.StatusOK); data != g.marker {
		t.Fatalf("wrong workspace on %s", phase)
	}
	g.resize(t, g.rows, g.cols)
	if err := g.term.WriteJSON(map[string]string{"type": "input", "data": phase + "\n"}); err != nil {
		t.Fatal(err)
	}
	checkInteractiveBytes(t, g.term, phase+" "+g.marker+"\n")
	if err := g.term.WriteMessage(websocket.BinaryMessage, []byte("raw\n")); err != nil {
		t.Fatal(err)
	}
	checkInteractiveBytes(t, g.term, "raw "+g.marker+"\n")
}

func (g *interactiveSession) resize(t *testing.T, rows, cols int) {
	t.Helper()
	if err := g.term.WriteJSON(map[string]any{"type": "resize", "rows": rows, "cols": cols}); err != nil {
		t.Fatal(err)
	}
	checkInteractiveBytes(t, g.term, fmt.Sprintf("%d %d\n", rows, cols))
}

func checkInteractiveBytes(t *testing.T, ws *websocket.Conn, want string) {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(8 * time.Second))
	var got string
	for len(got) < len(want) {
		kind, data, err := ws.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage {
			t.Fatalf("interactive response %d %q: %v", kind, data, err)
		}
		got += string(data)
	}
	if got != want {
		t.Fatalf("workspace response %q, want %q", got, want)
	}
}

func (g *interactiveSession) disconnected(t *testing.T) {
	t.Helper()
	for _, c := range []*websocket.Conn{g.ide, g.term} {
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, _, err := c.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseAbnormalClosure, websocket.CloseNoStatusReceived, websocket.CloseNormalClosure) {
			t.Fatal("expected disconnect on WSS loss", err)
		}
		_ = c.Close()
	}
	waitSSHWorkers(t, g.dir, 0)
}
