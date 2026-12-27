package service

import (
	"encoding/json"
	"testing"

	"github.com/cocofhu/grasp/link"
)

func TestTurnDeliveryFenceAndRelease(t *testing.T) {
	chats := NewSessionManager("chat")
	defer chats.Close()
	b, _ := chats.Get("chat")
	op, other := link.TurnOperation("head"), link.TurnOperation("other")
	stream := link.TurnReceipt{Op: link.TurnAccepted, OpID: op, ChatID: "chat", Epoch: 1, Generation: "original"}
	ack := link.TurnDelivery{Op: link.TurnAck, OpID: op, ChatID: "chat", Epoch: 1, Generation: "original", Position: 2, ReplyID: "reply:head"}
	b.execution = Operation{OpID: op, Epoch: 1}
	b.admittedOps = map[string]bool{op: true}
	chunk := json.RawMessage(`{"op":"event","data":{"type":"session_update"}}`)
	b.evLog.append(chunk, op)
	b.evLog.append(chunk, other)
	if _, ok := b.Delivery(stream); ok || b.Acknowledge(stream, ack) {
		t.Fatal("accepted an ACK before completion")
	}
	b.evLog.append(json.RawMessage(`{"op":"event","data":{"type":"prompt_done"}}`), op)
	// A late tool notification must not change the position being confirmed.
	b.evLog.append(chunk, op)
	for _, mutate := range []func(*link.TurnDelivery){
		func(d *link.TurnDelivery) { d.Op = link.TurnAccepted },
		func(d *link.TurnDelivery) { d.Epoch++ },
		func(d *link.TurnDelivery) { d.OpID = other },
		func(d *link.TurnDelivery) { d.Generation = "replacement" },
		func(d *link.TurnDelivery) { d.ChatID = "neighbor" },
		func(d *link.TurnDelivery) { d.Position++ },
		func(d *link.TurnDelivery) { d.ReplyID = "reply:other" },
	} {
		wrong := ack
		mutate(&wrong)
		if b.Acknowledge(stream, wrong) {
			t.Fatalf("accepted %+v", wrong)
		}
	}
	if b.CheckDelivery(Operation{OpID: other, Epoch: 3}, 2) || b.CheckDelivery(Operation{OpID: op, Epoch: 3}, 3) {
		t.Fatal("unrelated receipt advanced the fence")
	}
	if !b.CheckDelivery(Operation{OpID: op, Epoch: 2}, 2) || b.Acknowledge(stream, ack) {
		t.Fatal("stale ACK released a newer observer")
	}
	stream.Epoch, ack.Epoch = 2, 2
	if d, ok := b.Delivery(stream); !ok || d.Op != link.TurnConfirm || d.Position != 2 || d.ReplyID != "" {
		t.Fatalf("wrong pending result %+v", d)
	}
	if busy, _ := chats.RuntimeActivity(); !busy {
		t.Fatal("unconfirmed worker could be replaced")
	}
	if frames, ok := b.evLog.suffix(op, 0); !ok || len(frames) != 3 {
		t.Fatal("lost original frames")
	}
	if !b.Acknowledge(stream, ack) || !b.Acknowledge(stream, ack) {
		t.Fatal("expected idempotent release")
	}
	if busy, _ := chats.RuntimeActivity(); busy {
		t.Fatal("confirmed worker still busy")
	}
	b.evLog.append(chunk, op)
	if frames := b.evLog.snapshot(); len(frames) != 1 || b.evLog.turns[op].frames != nil || !b.admittedOps[op] {
		t.Fatal("leaked a payload or lost the admission fence")
	}
	if d, ok := b.Delivery(stream); !ok || d.Op != link.TurnReleased || d.ReplyID != ack.ReplyID {
		t.Fatal("lost release response")
	}
}
