package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

type platformResident struct{ *resident.Service }

func (*platformResident) Wake(context.Context, uint) error { return nil }

// Use the same running project and real queue in the generated-profile and
// two-Server tests. Only the remote checkout and the guest are substitutes.
func seedPlatformChats(t *testing.T, core *installationServices, p *projectServices, tools []string, keys ...string) []string {
	t.Helper()
	db := core.Storage.DB
	authtest.SeedAccount(t, db, "alice", "fixture", false)
	seedHandoffAgents(t, core)
	agent, ok := core.Agent.Catalog.Get("author")
	if !ok {
		t.Fatal("no fixture agent")
	}
	agent.Capabilities.Tools = tools
	if err := core.Agent.Catalog.Save(agent); err != nil {
		t.Fatal(err)
	}
	return createPlatformChats(t, core, p, keys...)
}

func createPlatformChats(t *testing.T, core *installationServices, p *projectServices, keys ...string) []string {
	t.Helper()
	var ids []string
	db := core.Storage.DB
	project, err := p.service.CreateProject(t.Context(), "alice", projectapi.ProjectInput{Name: "fixture", RequestID: "5dd5a90e-9a49-4aee-9d38-fc97d4f165b3"})
	if err != nil {
		t.Fatal(err)
	}
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("platform"), Token: "fixture", ProjectID: project.ID, ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		v, err := p.sessions.Create(t.Context(), "alice", opsapi.CreateInput{ProjectID: project.ID, RequestID: key, AgentName: "author"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}
	return ids
}

type runnerStart struct {
	op, token, worker, endpoint string
	complete                    chan struct{}
}

func (runnerStart) String() string   { return "[redacted]" }
func (runnerStart) GoString() string { return "[redacted]" }

func platformGuest(t *testing.T) (string, <-chan runnerStart, <-chan runnerStart) {
	t.Helper()
	starts := make(chan runnerStart, 8)
	observes := make(chan runnerStart, 8)
	origin, _ := sandboxtest.ACPServer(t)
	t.Cleanup(origin.Close)
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path != link.TurnStartPath && path != link.TurnObservePath {
			if r.Header.Get("X-Grasp-Platform-Authorization") != "" {
				t.Error("bearer on preparation")
			}
			origin.Config.Handler.ServeHTTP(w, r)
			return
		}
		ws := websocket.Upgrader{}
		c, err := ws.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		op := r.URL.Query().Get("operation")
		auth := r.Header.Get("X-Grasp-Platform-Authorization")
		item := runnerStart{op: op, worker: r.Header.Get("X-Grasp-Generation"), complete: make(chan struct{})}
		if path == link.TurnStartPath {
			if !item.receive(t, r, c) {
				return
			}
		} else if auth != "" {
			t.Error("bearer repeated on observation")
			return
		}
		if c.WriteJSON(sandboxtest.TurnSnapshot(r, nil)) != nil {
			return
		}
		if path == link.TurnStartPath {
			starts <- item
		} else {
			observes <- item
		}
		item.reply(t, c, r)
	}))
	t.Cleanup(bridge.Close)
	fg := sandboxtest.New(t)
	fg.RuntimeBinding = "fixture-generation"
	fg.SeedSession(sandboxtest.LocalID("platform"), bridge.Listener.Addr().String())
	return fg.Server.URL, starts, observes
}

// Only the Runner side observes the private HTTP upgrade headers.
func (item *runnerStart) receive(t *testing.T, r *http.Request, c *websocket.Conn) bool {
	t.Helper()
	_, msg, err := c.ReadMessage()
	if err != nil {
		return false
	}
	item.endpoint = r.Header.Get("X-Grasp-Platform-Endpoint")
	item.token = strings.TrimPrefix(r.Header.Get("X-Grasp-Platform-Authorization"), "Bearer ")
	var prompt struct{ Op, OpID, Text string }
	if !strings.HasPrefix(r.Header.Get("X-Grasp-Platform-Authorization"), "Bearer ") || item.token == "" || item.endpoint == "" || strings.Contains(item.endpoint, item.token) || item.worker == "" ||
		bytes.Contains(msg, []byte(item.token)) || strings.Contains(r.RequestURI, item.token) || json.Unmarshal(msg, &prompt) != nil || prompt.Op != link.TurnStart || prompt.OpID != item.op || prompt.Text == "" {
		t.Error("invalid start or credential in prompt/URL")
		return false
	}

	return true
}

func (item runnerStart) reply(t *testing.T, c *websocket.Conn, r *http.Request) {
	ctx := t.Context()
	op := item.op
	cancel := make(chan string, 1)
	receipt := make(chan link.TurnDelivery, 1)
	go func() {
		defer close(receipt)
		var msg link.TurnDelivery
		if c.ReadJSON(&msg) != nil {
			cancel <- ""
			return
		}
		if msg.Op == "cancel" {
			if msg.OpID != op || msg.Epoch <= 0 {
				t.Error("unscoped cancellation on managed turn")
				cancel <- ""
				return
			}
			cancel <- "cancelled"
			if c.ReadJSON(&msg) != nil {
				return
			}
		}
		receipt <- msg
	}()
	stop := "end_turn"
	select {
	case <-item.complete:
	case stop = <-cancel:
		if stop == "" {
			return
		}
	case <-ctx.Done():
		return
	}
	reply := map[string]any{"type": "session_update", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "local reply"}}}
	for i, body := range []map[string]any{reply, {"type": "prompt_done", "stopReason": stop}} {
		if c.WriteJSON(map[string]any{"op": "event", "opId": op, "turnSeq": i + 1, "data": body}) != nil {
			return
		}
	}
	select {
	case ack, ok := <-receipt:
		if !ok || !sandboxtest.ValidDelivery(ack, r) {
			t.Error("missing terminal delivery receipt")
			return
		}
		ack.Op = link.TurnReleased
		_ = c.WriteJSON(ack)
	case <-ctx.Done():
	}
}

func awaitRunnerStart(t *testing.T, starts <-chan runnerStart, turn string) runnerStart {
	t.Helper()
	select {
	case observed := <-starts:
		if observed.op != gateway.TurnOperation(turn) {
			t.Fatal("wrong operation")
		}
		return observed
	case <-time.After(20 * time.Second):
		t.Fatal("Worker did not receive the submitted turn")
	}
	return runnerStart{}
}
