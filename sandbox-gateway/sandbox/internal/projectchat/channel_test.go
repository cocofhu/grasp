package projectchat

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

func encodeChannel(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestChannelOnlyForPrivateStarts(t *testing.T) {
	op := link.TurnOperation("a")
	req := httptest.NewRequest(http.MethodGet, link.TurnStartPath+"?chat=chat&reuse=v1&operation="+op+"&epoch=1", nil)
	req.Header.Set(generationHeader, "worker")
	if reusableStart(req) {
		t.Fatal("public request opted into a private channel")
	}
	private := ReceivePlatform(req)
	if !reusableStart(private) {
		t.Fatal("missing negotiation")
	}
	private.URL.Path = link.TurnObservePath
	if reusableStart(private) {
		t.Fatal("observer opted into reuse")
	}
}

func TestChannelCommandsAreFencedAndGrantsStayWithRunner(t *testing.T) {
	a, b := link.TurnOperation("a"), link.TurnOperation("b")
	ch := turnChannel{worker: &worker{generation: "worker"}, chat: "c", id: a, epoch: 1}
	command := func(op, id string, epoch int64) []byte {
		return encodeChannel(t, map[string]any{"op": op, "opId": id, "epoch": epoch})
	}
	if ch.command(websocket.TextMessage, command(link.TurnStart, a, 1)) == nil {
		t.Fatal("initial start rejected")
	}
	release := &link.TurnDelivery{Op: link.TurnReleased, OpID: a, Epoch: 1, Generation: "worker", ChatID: "c"}
	body := command(link.TurnStart, b, 2)
	envelope := encodeChannel(t, link.NextTurn{Command: body, Endpoint: "http://local/mcp", Authorization: "Bearer fixture"})
	if ch.command(websocket.BinaryMessage, envelope) != nil {
		t.Fatal("second start before release")
	}
	if ch.command(websocket.TextMessage, body) != nil {
		t.Fatal("unwrapped second start")
	}
	for _, invalid := range [][]byte{
		encodeChannel(t, link.NextTurn{Command: command(link.TurnStart, a, 2)}),
		encodeChannel(t, link.NextTurn{Command: command(link.TurnStart, b, 1)}),
		encodeChannel(t, link.NextTurn{Command: command("cancel", b, 2)}),
		encodeChannel(t, link.NextTurn{Command: body, Endpoint: "http://local/mcp"}),
	} {
		ch.released.Store(release)
		if ch.command(websocket.BinaryMessage, invalid) != nil {
			t.Fatal("invalid operation accepted")
		}
	}
	ch.released.Store(release)
	if got := ch.command(websocket.BinaryMessage, envelope); !bytes.Equal(got, body) || ch.worker.platform.current.authorization != "Bearer fixture" {
		t.Fatal("grant leaked to Worker or was lost")
	}
	for _, op := range []string{"steer", "cancel", link.TurnAck} {
		if ch.command(websocket.TextMessage, command(op, a, 1)) != nil || ch.command(websocket.TextMessage, command(op, b, 2)) == nil {
			t.Fatalf("wrong operation for %s", op)
		}
	}
	ch.released.Store(release)
	third := encodeChannel(t, link.NextTurn{Command: command(link.TurnStart, link.TurnOperation("c"), 3)})
	if ch.command(websocket.BinaryMessage, third) != nil {
		t.Fatal("stale release allowed another start")
	}
	ch.released.Store(&link.TurnDelivery{Op: link.TurnReleased, OpID: b, Epoch: 2, Generation: "worker", ChatID: "c"})
	if ch.command(websocket.BinaryMessage, third) == nil || ch.worker.platform.current.authorization != "" {
		t.Fatal("tool-free turn retained previous grant")
	}
}

func channelPair(t *testing.T) (*websocket.Conn, *websocket.Conn) {
	t.Helper()
	peer := make(chan *websocket.Conn, 1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		peer <- conn
	}))
	defer s.Close()
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	other := <-peer
	t.Cleanup(func() { _ = c.Close(); _ = other.Close() })
	return c, other
}

func TestReleasedChannelExpiresWhileWorkerCanRemainAlive(t *testing.T) {
	controller, client := channelPair(t)
	workerEnd, workerConn := channelPair(t)
	ch := turnChannel{worker: &worker{}, id: link.TurnOperation("first"), epoch: 1}
	done := make(chan struct{})
	go func() { defer close(done); ch.relay(client, workerEnd, 50*time.Millisecond) }()
	if err := workerConn.WriteJSON(link.TurnDelivery{Op: link.TurnReleased, OpID: ch.id, Epoch: 1}); err != nil {
		t.Fatal(err)
	}
	_ = controller.SetReadDeadline(time.Now().Add(4 * time.Second))
	var ack link.TurnDelivery
	if err := controller.ReadJSON(&ack); err != nil || ack.Op != link.TurnReleased {
		t.Fatal("missing release", err)
	}
	_, _, err := controller.ReadMessage()
	if err == nil || ch.released.Load() != nil {
		t.Fatal("idle channel did not close")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("relay did not exit")
	}
}
