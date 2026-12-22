package handlers

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

func chatSubscriptionWSPair(t *testing.T, ch <-chan turnqueue.Event, write func(any) error) (*websocket.Conn, <-chan struct{}) {
	t.Helper()
	pumpDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(pumpDone)
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		if write == nil {
			write = conn.WriteJSON
		}
		pumpChatSubscription(conn, ch, write, nil, nil)
	}))
	t.Cleanup(srv.Close)

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn, pumpDone
}

func requirePumpedSocketClosed(t *testing.T, conn *websocket.Conn, pumpDone <-chan struct{}) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("websocket read succeeded after the subscription writer stopped")
	} else {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			t.Fatal("websocket stayed open until the read deadline")
		}
	}
	select {
	case <-pumpDone:
	case <-time.After(time.Second):
		t.Fatal("subscription writer did not return")
	}
}

func TestPumpChatSubscriptionClosesWebSocket(t *testing.T) {
	ch := make(chan turnqueue.Event, 1)
	conn, pumpDone := chatSubscriptionWSPair(t, ch, nil)
	ch <- turnqueue.Event{Type: turnqueue.FrameSession, Event: turnqueue.EventTurnDone, Payload: map[string]any{"interrupted": false}}

	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read forwarded frame: %v", err)
	}
	var frame map[string]any
	if err := json.Unmarshal(data, &frame); err != nil {
		t.Fatalf("decode forwarded frame: %v", err)
	}
	if frame["event"] != turnqueue.EventTurnDone || frame["interrupted"] != false {
		t.Fatalf("forwarded frame = %#v", frame)
	}

	close(ch)
	requirePumpedSocketClosed(t, conn, pumpDone)
}

func TestPumpSubscriptionCloseWhileWriteBlocked(t *testing.T) {
	ch := make(chan turnqueue.Event, 1)
	ch <- turnqueue.Event{Type: turnqueue.FrameSession, Event: turnqueue.EventTurnDone, Payload: map[string]any{}}
	writeEntered := make(chan struct{})
	unblockWrite := make(chan struct{})
	conn, pumpDone := chatSubscriptionWSPair(t, ch, func(any) error {
		close(writeEntered)
		<-unblockWrite
		return nil
	})

	select {
	case <-writeEntered:
	case <-time.After(time.Second):
		close(unblockWrite)
		t.Fatal("blocking writer was not entered")
	}
	close(ch)
	select {
	case <-pumpDone:
	case <-time.After(250 * time.Millisecond):
		t.Error("pump remained blocked after the subscription channel closed")
	}
	_ = conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Error("websocket stayed open while the data write was still blocked")
	}
	close(unblockWrite)
	select {
	case <-pumpDone:
	case <-time.After(time.Second):
		t.Fatal("pump did not exit after the blocked writer was released")
	}
}

func TestPumpChatSubscriptionWriteFailureClosesWebSocket(t *testing.T) {
	ch := make(chan turnqueue.Event, 1)
	ch <- turnqueue.Event{Type: turnqueue.FrameSession, Event: turnqueue.EventError, Payload: map[string]any{}}
	writeCalled := make(chan any, 1)
	writeErr := errors.New("injected write failure")
	conn, pumpDone := chatSubscriptionWSPair(t, ch, func(v any) error {
		writeCalled <- v
		return writeErr
	})

	requirePumpedSocketClosed(t, conn, pumpDone)
	select {
	case v := <-writeCalled:
		frame, ok := v.(map[string]any)
		if !ok || frame["event"] != turnqueue.EventError {
			t.Fatalf("written frame = %#v", v)
		}
	default:
		t.Fatal("injected writer was not called")
	}
}

func TestPumpChatSubscriptionDeliversFinalSnapshotBeforeClosing(t *testing.T) {
	stream := turnqueue.NewStream(4)
	ch, stop := stream.Subscribe(func() (map[string]any, bool) {
		return map[string]any{"busy": false}, false
	}, -1)
	defer stop()
	stream.Session(turnqueue.EventQueueState, map[string]any{"sessionDeleted": true}, turnqueue.KeepFinal)
	// Both frames and the channel close can be ready before the first write.
	conn, pumpDone := chatSubscriptionWSPair(t, ch, nil)
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	for _, terminal := range []bool{false, true} {
		var frame struct {
			Event          string
			SessionDeleted bool
		}
		if err := conn.ReadJSON(&frame); err != nil {
			t.Fatalf("reading terminal=%v: %v", terminal, err)
		}
		if frame.Event != turnqueue.EventQueueState || frame.SessionDeleted != terminal {
			t.Fatalf("received %+v, want terminal=%v", frame, terminal)
		}
	}
	requirePumpedSocketClosed(t, conn, pumpDone)
}
