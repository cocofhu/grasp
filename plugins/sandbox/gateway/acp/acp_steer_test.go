package acp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// steerBridge is a fake bridge whose chats stay open until steered (or
// cancelled). ack decides the steer_ack status; "" sends none.
type steerBridge struct {
	capable bool
	ack     SteerStatus
	mu      sync.Mutex
	steers  []map[string]any
}

func (b *steerBridge) handle(conn *websocket.Conn, op string, msg map[string]any) {
	switch op {
	case "connect":
		_ = conn.WriteJSON(map[string]any{"op": "connected", "sessionId": "s", "connectId": msg["connectId"], "resumed": false, "capabilities": map[string]any{"steer": b.capable}})
	case "chat":
		_ = conn.WriteJSON(chunkFrame("a"))
	case "cancel":
		_ = conn.WriteJSON(doneFrame())
	case "steer":
		b.mu.Lock()
		b.steers = append(b.steers, msg)
		b.mu.Unlock()
		opID, _ := msg["opId"].(string)
		steerID, _ := msg["steerId"].(string)
		// An ack for another client's steer must not satisfy this one.
		_ = conn.WriteJSON(map[string]any{"op": "steer_ack", "steerId": "someone-else", "status": "failed"})
		if b.ack == "" {
			return
		}
		frame := map[string]any{"op": "steer_ack", "steerId": steerID, "turnOpId": opID, "status": string(b.ack)}
		if b.ack == SteerFailed {
			frame["message"] = "broken pipe"
		}
		_ = conn.WriteJSON(frame)
		if b.ack == SteerDelivered {
			_ = conn.WriteJSON(tagged(map[string]any{"op": "event", "data": map[string]any{"type": "user_steer", "steerId": steerID, "text": msg["text"]}}, opID))
			_ = conn.WriteJSON(tagged(chunkFrame("b"), opID))
			_ = conn.WriteJSON(tagged(doneFrame(), opID))
		}
	}
}

// startSteerTurn runs a chat in the background and returns once it is in flight.
func startSteerTurn(t *testing.T, c *ACPClient) (<-chan *ChatResult, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	out := make(chan *ChatResult, 1)
	go func() {
		res, _ := c.ChatStructured(ctx, "hi", nil)
		out <- res
	}()
	deadline := time.Now().Add(3 * time.Second)
	for c.InFlightOpID() == "" {
		if time.Now().After(deadline) {
			t.Fatal("turn never started")
		}
		time.Sleep(2 * time.Millisecond)
	}
	return out, cancel
}

func TestSteerDeliversIntoInFlightTurn(t *testing.T) {
	b := &steerBridge{capable: true, ack: SteerDelivered}
	h, p := wsServer(t, b.handle)
	c := connectAndClient(t, h, p)
	store := blob.NewMemory()
	ref, err := store.Put(context.Background(), strings.NewReader("png"), blob.Meta{MimeType: "image/png", Name: "a.png"})
	if err != nil {
		t.Fatal(err)
	}
	c.WithBlobs(store)
	if !c.SupportsSteer() {
		t.Fatal("connected frame announced steer")
	}
	if st, err := c.Steer(context.Background(), "early", nil); st != SteerNoTurn || err != nil {
		t.Fatalf("steer without a turn = %q %v", st, err)
	}
	turn, _ := startSteerTurn(t, c)
	opID := c.InFlightOpID()
	images := []blob.PromptImage{{Ref: ref.String(), MimeType: "image/png", Name: "a.png"}}
	st, err := c.Steer(context.Background(), "also this", images)
	if st != SteerDelivered || err != nil {
		t.Fatalf("steer = %q %v", st, err)
	}
	res := <-turn
	if res == nil || res.Narration != "a\n\nb" {
		t.Fatalf("turn = %+v", res)
	}
	if len(res.Steers) != 1 || res.Steers[0] != "also this" {
		t.Fatalf("turn inputs = %v", res.Steers)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.steers) != 1 || b.steers[0]["opId"] != opID || b.steers[0]["text"] != "also this" || b.steers[0]["images"] == nil {
		t.Fatalf("steer frame = %v (turn %s)", b.steers, opID)
	}
}

func TestSteerWithoutCapabilityIsUnsupported(t *testing.T) {
	b := &steerBridge{capable: false, ack: SteerDelivered}
	h, p := wsServer(t, b.handle)
	c := connectAndClient(t, h, p)
	turn, stop := startSteerTurn(t, c)
	if st, err := c.Steer(context.Background(), "x", nil); st != SteerUnsupported || err != nil {
		t.Fatalf("steer = %q %v", st, err)
	}
	b.mu.Lock()
	sent := len(b.steers)
	b.mu.Unlock()
	if sent != 0 {
		t.Fatal("an incapable session must not be sent steer frames")
	}
	stop()
	<-turn
}

func TestSteerAckStatuses(t *testing.T) {
	for _, tc := range []struct {
		ack     SteerStatus
		wantErr string
	}{
		{ack: SteerNoTurn},
		{ack: SteerDeclined},
		{ack: SteerUnsupported},
		{ack: SteerFailed, wantErr: "broken pipe"},
	} {
		t.Run(string(tc.ack), func(t *testing.T) {
			b := &steerBridge{capable: true, ack: tc.ack}
			h, p := wsServer(t, b.handle)
			c := connectAndClient(t, h, p)
			turn, stop := startSteerTurn(t, c)
			st, err := c.Steer(context.Background(), "x", nil)
			if st != tc.ack || (tc.wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("steer = %q %v", st, err)
			}
			stop()
			<-turn
		})
	}
}

// A steer waits as long as its turn runs; once the turn has ended an answer
// that never comes is given up on.
func TestSteerWaitEnds(t *testing.T) {
	old := steerSettleWait
	steerSettleWait = 50 * time.Millisecond
	t.Cleanup(func() { steerSettleWait = old })
	b := &steerBridge{capable: true}
	h, p := wsServer(t, b.handle)
	c := connectAndClient(t, h, p)
	turn, stop := startSteerTurn(t, c)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Steer(ctx, "x", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled steer = %v", err)
	}
	steered := make(chan error, 1)
	go func() {
		_, err := c.Steer(context.Background(), "x", nil)
		steered <- err
	}()
	select {
	case err := <-steered:
		t.Fatalf("steer gave up while its turn was running: %v", err)
	case <-time.After(4 * steerSettleWait):
	}
	stop()
	<-turn
	select {
	case err := <-steered:
		if err == nil || !strings.Contains(err.Error(), "after the turn ended") {
			t.Fatalf("unanswered steer = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("steer still waiting after its turn ended")
	}
	c.Close()
	if _, err := c.Steer(context.Background(), "x", nil); !errors.Is(err, ErrConnClosed) {
		t.Fatalf("steer on a closed client = %v", err)
	}
}

func TestDeliveredSteerRequiresMatchingOperation(t *testing.T) {
	const item = "b3070f26-e538-431b-b9ee-43fe5cf20c4a"
	op := link.TurnOperation("active")
	raw := `{"op":"event","opId":"` + op + `","data":{"type":"user_steer","opId":"` + op + `","steerId":"s-active.` + item + `"}}`

	if got := DeliveredSteer(json.RawMessage(raw), "active"); got != item {
		t.Fatalf("delivery id %q", got)
	}
	for _, wrong := range []string{
		strings.Replace(raw, "s-active.", "s-other.", 1),
		strings.Replace(raw, op, link.TurnOperation("other"), 1),
		strings.Replace(raw, `"opId":"`+op+`","steerId"`, `"opId":"g-other","steerId"`, 1),
		strings.Replace(raw, "user_steer", "agent_message_chunk", 1),
		strings.Replace(raw, item, "missing", 1),
	} {
		if id := DeliveredSteer(json.RawMessage(wrong), "active"); id != "" {
			t.Fatalf("unrelated event confirmed %q", id)
		}
	}
}
