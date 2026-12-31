package resident

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

func TestWakeProbesOnlyTheReleasedChat(t *testing.T) {
	guest, _ := sandboxtest.ACPServer(t)
	defer guest.Close()
	var logins, probes, binds atomic.Int32
	var reject atomic.Int32
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/login":
			logins.Add(1)
		case r.URL.Query().Get("probe") == "ready":
			probes.Add(1)
		case r.Method == http.MethodPut:
			binds.Add(1)
			if r.Header.Get("X-Grasp-Chat") == "" || r.Header.Get("Cookie") != "agentchat_session=test-cookie" {
				t.Error("missing signature or login on chat binding")
			}
			if status := reject.Swap(0); status != 0 {
				w.WriteHeader(int(status))
				return
			}
			w.Header().Set(link.TurnReuseHeader, link.TurnReuseV1)
		case r.URL.Path == link.TurnStartPath:
			serveReleasedTurn(t, w, r)
			return
		}
		guest.Config.Handler.ServeHTTP(w, r)
	}))
	defer bridge.Close()
	db := newTestDB(t)
	svc := newSandboxService(t, db, &dockerState{acpPort: bridge.Listener.Addr().(*net.TCPAddr).Port})
	svc.conversationBridgeReady = nil
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	id := assertConcurrentProjectStart(t, svc, "project", nil)
	defer svc.disconnectSessions(id)
	if err := svc.WaitReady(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	agent := agentapi.Agent{Name: "writer", AcpBackend: clicatalog.BackendCursor, ModelBinding: sandboxTestModelBinding()}
	row := conversationschema.Conversation{ID: "session", UserID: "alice", AgentName: agent.Name, SandboxID: id, ProjectID: "project", SpaceID: "default", WorkDir: ".", ChatID: "worker", Status: sessionstate.Running}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.BindChat(ctx, fixtureBinding(&row), agent, ""); err != nil {
		t.Fatal(err)
	}
	turn := gateway.WithExecution(gateway.WithWorkerGeneration(ctx, svc.SessionClient(row.ID).WorkerGeneration()), "first", 1)
	var events projectTurnEvents
	if _, _, err := svc.RunChat(turn, fixtureBinding(&row), "first", nil, nil, events.record); err != nil {
		t.Fatal(err)
	}
	wake := func(chat string, want int32) {
		t.Helper()
		logins.Store(0)
		probes.Store(0)
		if err := svc.Wake(sandboxops.WithChatWake(ctx, row.ID, chat), id); err != nil {
			t.Fatal(err)
		}
		if logins.Load() != want || probes.Load() != want {
			t.Fatalf("wake %q: got %d logins and %d readiness handshakes, want %d each", chat, logins.Load(), probes.Load(), want)
		}
	}
	wake(row.ChatID, 1)
	if err := events.confirm(turn, svc, row, agent, "first"); err != nil {
		t.Fatal(err)
	}
	wake(row.ChatID, 0)
	bind := func() error {
		t.Helper()
		logins.Store(0)
		binds.Store(0)
		_, err := svc.BindChat(ctx, fixtureBinding(&row), agent, "")
		return err
	}
	prior := svc.SessionClient(row.ID)
	if err := bind(); err != nil || binds.Load() != 1 || logins.Load() != 0 || svc.SessionClient(row.ID) != prior {
		t.Fatalf("warm rebind: %d logins, %d requests, err=%v", logins.Load(), binds.Load(), err)
	}
	wake("sibling", 1)
	reject.Store(http.StatusUnauthorized)
	if err := bind(); err != nil || binds.Load() != 2 || logins.Load() == 0 || svc.SessionClient(row.ID) == prior {
		t.Fatalf("expired bridge login: %d logins, %d requests, err=%v", logins.Load(), binds.Load(), err)
	}
	svc.disconnectSessions(id)
	wake(row.ChatID, 1)
}

func serveReleasedTurn(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	h := http.Header{}
	h.Set(link.TurnReuseHeader, link.TurnReuseV1)
	c, err := (&websocket.Upgrader{}).Upgrade(w, r, h)
	if err != nil {
		t.Error(err)
		return
	}
	defer func() { _ = c.Close() }()
	var start link.TurnDelivery
	if c.ReadJSON(&start) != nil || start.Op != link.TurnStart {
		t.Error("missing prompt")
		return
	}
	_ = c.WriteJSON(sandboxtest.TurnSnapshot(r, nil))
	_ = c.WriteJSON(map[string]any{"op": "event", "opId": start.OpID, "turnSeq": 1, "data": map[string]string{"type": "prompt_done", "stopReason": "end_turn"}})
	sandboxtest.ReleaseTurn(t, c, r)
	_, _, _ = c.ReadMessage()
}
