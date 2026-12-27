package session

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// Transfer before the first result, between calls and after both results.
// The worker has only the suffix, including a late copy and a conflict.
func TestExternalActionStreamPostgres(t *testing.T) {
	for _, after := range []int{1, 2, 4} {
		t.Run("after="+strconv.Itoa(after), func(t *testing.T) {
			checkActionStream(t, after)
		})
	}
}

func actionStreamFrames(t *testing.T, op string) []json.RawMessage {
	t.Helper()
	start := func(id string) any {
		return toolEvent(op, map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "externalAction": "send", "status": "in_progress"})
	}
	result := func(id, value string) any {
		return toolEvent(op, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed", "rawOutput": value})
	}
	first := result(fixtureCall, "first-"+fixtureReceiptBody())
	return numberedTurnFrames(t, []any{
		start(fixtureCall), first, start(receiptedCall), result(receiptedCall, "second-"+fixtureReceiptBody()),
		first, result(receiptedCall, "conflicting-result"),
		conversationChunk(op, "agent_message_chunk", sameChunk), conversationChunk(op, "agent_message_chunk", sameChunk),
		map[string]any{"op": "event", "opId": op, "data": map[string]string{"type": "prompt_done", "stopReason": "end_turn"}},
	})
}

func checkActionStream(t *testing.T, after int) {
	t.Helper()
	origin, _ := sandboxtest.ACPServer(t)
	t.Cleanup(origin.Close)
	var starts, observes atomic.Int32
	stop := make(chan struct{})
	disconnect := sync.OnceFunc(func() { close(stop) })
	defer disconnect()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != link.TurnStartPath && r.URL.Path != link.TurnObservePath {
			origin.Config.Handler.ServeHTTP(w, r)
			return
		}
		up := websocket.Upgrader{}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = c.Close() }()
		q := r.URL.Query()
		op := q.Get("operation")
		frames := actionStreamFrames(t, op)
		if r.URL.Path == link.TurnObservePath {
			if observes.Add(1) != 1 || q.Get("after") != strconv.Itoa(after) || q.Has("receiptCallId") {
				t.Errorf("unexpected observation %s", r.URL)
				return
			}
			_ = c.WriteJSON(sandboxtest.TurnSnapshot(r, frames[after:]))
			sandboxtest.ReleaseTurn(t, c, r)
			return
		}
		var msg struct{ Op, OpID string }
		if starts.Add(1) != 1 || c.ReadJSON(&msg) != nil || msg.Op != link.TurnStart || msg.OpID != op {
			t.Error("unexpected start")
			return
		}
		_ = c.WriteJSON(sandboxtest.TurnSnapshot(r, nil))
		for _, frame := range frames[:after] {
			_ = c.WriteMessage(websocket.TextMessage, frame)
		}
		<-stop
	}))
	t.Cleanup(srv.Close)
	s, peer := streamReplica(t, srv.Listener.Addr().(*net.TCPAddr).Port)
	row := streamChatRow(t, s, testProject(t, s, nil))
	live, _ := streamSubscribe(t, s, row, -1, "")
	d := deltaTrace{turn: streamStart(t, s, row, "two actions")}
	stream := s.lookup(row.ID).stream
	waitFor(t, "committed receipts", func() bool {
		position, _, err := stream.TurnPrefix(t.Context(), d.turn)
		return err == nil && position == after
	})
	original := actionStreamFrames(t, gateway.TurnOperation(d.turn))
	if after >= 2 {
		before := stream.LastSeq()
		retry := bytes.Replace(original[1], []byte("first-"), []byte("changed-"), 1)
		saved, ok := stream.CommitDelta(d.turn, retry, 2)
		if !ok || !bytes.Equal(saved, original[1]) || stream.LastSeq() != before {
			t.Fatal("same-position retry replaced the first receipt")
		}
	}
	leaveAbandonedHead(t, s, row.ID)
	peer.RestoreQueuedTurns()
	d.read(t, live, "")
	assertStreamReply(t, peer, row, d, []string{sameChunk, sameChunk})
	disconnect()
	waitFor(t, "original connection retired", s.findQueue(row.ID).Idle)
	if starts.Load() != 1 || observes.Load() != 1 || d.position != len(original) || d.tools != 2 {
		t.Fatalf("starts=%d observes=%d positions=%d tools=%d", starts.Load(), observes.Load(), d.position, d.tools)
	}
	for j, i := range []int{1, 3} {
		if !bytes.Equal(original[i], d.frames[i]) || bytes.Contains(d.frames[j+4], []byte("toolCallId")) {
			t.Fatalf("changed or duplicated result at %d", i+1)
		}
	}
	want := append(original[:4:4], original[6:]...)
	if !reflect.DeepEqual(conversationReplyOf(want), conversationReplyOf(d.frames)) {
		t.Fatal("recovered tools or text differ from the original results")
	}
}
