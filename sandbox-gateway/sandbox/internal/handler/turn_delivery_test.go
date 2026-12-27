package handler

import (
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

func TestTurnRemindsUntilMatchingReceipt(t *testing.T) {
	effects := installCountingAgent(t)
	base := turnWorker(t, "one")
	prepareTurnWorker(t, base)
	op := link.TurnOperation("head")
	open := func(path string, epoch int) *websocket.Conn {
		t.Helper()
		url := base + path + "&operation=" + op + "&chat=chat&epoch=" + strconv.Itoa(epoch)
		c, _, err := websocket.DefaultDialer.Dial(url, http.Header{"X-Grasp-Generation": {"one"}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		return c
	}
	c := open(link.TurnStartPath+"?after=0", 2)
	if err := c.WriteJSON(map[string]any{"op": link.TurnStart, "opId": op, "epoch": 2, "text": "count"}); err != nil {
		t.Fatal(err)
	}
	expectTurnDone(t, c, op)
	first := nextDelivery(t, c)
	if first.Op != link.TurnConfirm || first.OpID != op || first.Epoch != 2 || first.Position <= 0 || first.Generation != "one" ||
		first.ChatID != "chat" || first.ReplyID != "" || nextDelivery(t, c) != first {
		t.Fatal("reminder changed", first)
	}
	_ = c.Close()
	path := link.TurnObservePath + "?final=1&after=" + strconv.Itoa(first.Position)
	peer := open(path, 3)
	first.Epoch = 3
	if nextDelivery(t, peer) != first {
		t.Fatal("missing reminder after disconnect")
	}
	ack := first
	ack.Op, ack.ReplyID = link.TurnAck, "reply:head"
	if err := peer.WriteJSON(ack); err != nil {
		t.Fatal(err)
	}
	ack.Op = link.TurnReleased
	if nextDelivery(t, peer) != ack {
		t.Fatal("unconfirmed release")
	}
	// A lost release response requires only the tombstone. There should
	// be no further reminder, native prompt or tool call.
	recheck := open(path, 3)
	if nextDelivery(t, recheck) != ack {
		t.Fatal("worker retained the result")
	}
	if _, _, err := recheck.ReadMessage(); err == nil {
		t.Fatal("another reminder after release")
	}
	if data, err := os.ReadFile(effects); err != nil || string(data) != "native\nappend\n" {
		t.Fatalf("effects %q %v", data, err)
	}
}

func nextDelivery(t *testing.T, c *websocket.Conn) link.TurnDelivery {
	t.Helper()
	for {
		var d link.TurnDelivery
		if err := c.ReadJSON(&d); err != nil {
			t.Fatal(err)
		}
		if d.Op == link.TurnConfirm || d.Op == link.TurnReleased {
			return d
		}
	}
}
