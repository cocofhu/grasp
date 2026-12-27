package session

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Drive the journal before the transcript callback. Once the cursor advances,
// the next reader must be able to account for the delivery from SQL alone.
func TestExternalActionCheckpointPostgres(t *testing.T) {
	t.Setenv("GRASP_TEST_S3", databasetest.S3Server(t).Endpoint)
	db := openActionDB(t, config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)})
	store := turnqueue.NewPendingStore(db).Fenced()
	defer store.StopEdits()
	const key = "chat"
	head := &conversationTurn{ID: "a", Claim: "owner"}
	body, err := json.Marshal(head)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(key, []turnqueue.PendingTurn{{ID: head.ID, Started: true, Payload: body}}); err != nil {
		t.Fatal(err)
	}
	chat := &conversationChat{id: key, stream: turnqueue.NewStream(8)}
	chat.stream.Bind(store, key)
	chat.stream.Session(turnqueue.EventTurnBegin, nil, turnqueue.KeepBegin)
	a := &actionReader{chat: chat, store: store, head: head, op: gateway.TurnOperation(head.ID), seen: map[string]bool{}}
	chat.stream.PrepareAcp(a.prepare)
	defer chat.stream.PrepareAcp(nil)
	frame := func(value any) json.RawMessage {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	start := (&actionFixture{}).startEvent(a.op)
	start["turnSeq"] = 1
	raw := frame(start)
	before := chat.stream.LastSeq()
	head.Claim = "stale"
	if chat.stream.PublishAcp(raw, 1) || chat.stream.LastSeq() != before || len(a.calls) != 0 {
		t.Fatal("advanced on rejected evidence")
	}
	head.Claim = "owner"
	if !chat.stream.PublishAcp(raw, 1) || chat.stream.LastSeq() != before+1 {
		t.Fatal("retry failed")
	}
	evidence, err := store.ActionEvidenceFor(t.Context(), key, head.ID, head.Claim)
	if err != nil || len(evidence) != 1 || evidence[0].CallID != fixtureCall || len(evidence[0].Receipt) != 0 {
		t.Fatal("unaccounted action", err)
	}
	result := toolEvent(a.op, map[string]any{"sessionUpdate": "tool_call_update", "status": "completed", "toolCallId": fixtureCall, "rawOutput": "received"})
	result["turnSeq"] = 2
	receipt := frame(result)
	if !chat.stream.PublishAcp(receipt, 2) {
		t.Fatal("receipt rejected")
	}
	conflict := toolEvent(a.op, map[string]any{"sessionUpdate": "tool_call_update", "status": "failed", "toolCallId": fixtureCall, "rawOutput": "late", "rawInput": "private"})
	conflict["turnSeq"] = 3
	if !chat.stream.PublishAcp(frame(conflict), 3) || chat.stream.LastSeq() != before+3 {
		t.Fatal("late receipt blocked the journal")
	}
	a.calls, err = store.ActionEvidenceFor(t.Context(), key, head.ID, head.Claim)
	if err != nil || len(a.calls) != 1 || !strings.Contains(string(a.calls[0].Receipt), "received") {
		t.Fatal("missing receipt", err)
	}
	peer := turnqueue.NewPendingStore(db).Fenced()
	defer peer.StopEdits()
	replica := turnqueue.NewStream(8)
	replica.Bind(peer, key)
	if err := replica.CatchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkReceiptReplay(t, replica, before, a.calls[0].Receipt)
	out := conversationops.TurnOutput{Events: []json.RawMessage{receipt}}
	a.reconcile(t.Context(), conversationTurnPrep{resumeID: head.ID}, &out)
	if len(out.Events) != 1 || string(out.Events[0]) != string(receipt) {
		t.Fatal("duplicated or replaced a restored receipt")
	}
}

// A new subscriber must see the first receipt exactly once and no conflicting
// payload. The later source position is still part of the ordered journal.
func checkReceiptReplay(t *testing.T, replica *turnqueue.Stream, before int, first json.RawMessage) {
	t.Helper()
	frames, stop := replica.Subscribe(func() (map[string]any, bool) { return nil, true }, before+1)
	defer stop()
	if len(frames) != 3 {
		t.Fatal("expected snapshot and two positions", len(frames))
	}
	<-frames
	if ev := <-frames; ev.Type != turnqueue.FrameAcp || ev.Seq != before+2 || string(ev.Data) != string(first) {
		t.Fatal("first receipt changed on replay")
	}
	ev := <-frames
	var pos struct{ TurnSeq int }
	if err := json.Unmarshal(ev.Data, &pos); err != nil || pos.TurnSeq != 3 || ev.Seq != before+3 || ev.Type != turnqueue.FrameAcp {
		t.Fatal("wrong duplicate position", err)
	}
	for _, value := range []string{"toolCallId", "received", "late", "private"} {
		if strings.Contains(string(ev.Data), value) {
			t.Fatal("duplicate reached replay", value)
		}
	}
}
