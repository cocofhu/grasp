package sandboxtest

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

func TestACPFinalObservationIsReadOnly(t *testing.T) {
	var prompts atomic.Int32
	srv, _ := ACPServerFramesOnChat(t, func([]byte) { prompts.Add(1) },
		map[string]any{"type": "prompt_begin"}, map[string]any{"type": "prompt_done"})
	defer srv.Close()
	dial := func(path, generation string) *websocket.Conn {
		t.Helper()
		c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+path, http.Header{"X-Grasp-Generation": {generation}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		return c
	}
	const gen = "fixture-chat"
	op := link.TurnOperation("original")
	start := dial(link.TurnStartPath+"?chat=chat&epoch=1&operation="+op, gen)
	if err := start.WriteJSON(link.TurnDelivery{Op: link.TurnStart, OpID: op, Epoch: 1}); err != nil {
		t.Fatal(err)
	}
	for range 3 { // Admission, prompt_begin and prompt_done.
		if _, _, err := start.ReadMessage(); err != nil {
			t.Fatal(err)
		}
	}
	_ = start.Close()
	path := link.TurnObservePath + "?chat=chat&epoch=2&operation=" + op + "&after=2&final=1"
	for _, wrong := range []string{
		strings.Replace(path, "chat=chat", "chat=other", 1),
		strings.Replace(path, op, link.TurnOperation("other"), 1),
		strings.Replace(path, "epoch=2", "epoch=1", 1),
		strings.Replace(path, "after=2", "after=1", 1),
		strings.TrimSuffix(path, "&final=1"),
		path + "&receiptCallId=other",
	} {
		expectClosedObserver(t, dial(wrong, gen))
	}
	expectClosedObserver(t, dial(path, "replacement"))

	confirm := link.TurnDelivery{Op: link.TurnConfirm, OpID: op, ChatID: "chat", Epoch: 2, Position: 2, Generation: gen}
	ack := confirm
	ack.Op, ack.ReplyID = link.TurnAck, "reply:original"
	stale, wrongPosition, wrongReply := ack, ack, ack
	stale.Epoch--
	wrongPosition.Position--
	wrongReply.ReplyID = "reply:other"
	for _, send := range []link.TurnDelivery{
		{Op: link.TurnStart, OpID: op, Epoch: 2},
		stale, wrongPosition, wrongReply, ack,
	} {
		c := dial(path, gen)
		var got link.TurnDelivery
		if err := c.ReadJSON(&got); err != nil || got != confirm {
			t.Fatalf("confirm = %+v, err = %v", got, err)
		}
		if err := c.WriteJSON(send); err != nil {
			t.Fatal(err)
		}
		if send == ack {
			released := ack
			released.Op = link.TurnReleased
			if err := c.ReadJSON(&got); err != nil || got != released {
				t.Fatalf("release = %+v, err = %v", got, err)
			}
		}
		expectClosedObserver(t, c)
	}
	if acks := ObservedTurnACKs(srv); len(acks) != 1 || acks[0] != ack || prompts.Load() != 1 {
		t.Fatalf("ACKs = %+v, prompts = %d", acks, prompts.Load())
	}
}

func expectClosedObserver(t *testing.T, c *websocket.Conn) {
	t.Helper()
	if _, data, err := c.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseAbnormalClosure, websocket.CloseNormalClosure) {
		t.Fatalf("expected observer to close, got %s, err = %v", data, err)
	}
}
