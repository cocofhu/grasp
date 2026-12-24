package session

import (
	"context"
	"testing"
	"time"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

type deliveredReceipt bool

func (r deliveredReceipt) InsertDelivery(context.Context) (bool, error) { return bool(r), nil }

func TestPeerArtifactStreamsOnceBeforeCompletion(t *testing.T) {
	chat := newGateChat(true)
	defer chat.release()
	s, id := startSteerConversation(t, chat)
	peer, _ := newSiblingController(t, s)
	frames, stop, err := s.Subscribe(id, "alice", -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if _, err := s.SendWithReferences(id, "alice", "report", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "first prompt", chat.started)
	for i, origin := range []*Service{peer, s} {
		turn, err := origin.CurrentArtifactTurn(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		target := attachments.DeliveryTarget{SessionID: id, TurnID: turn.TurnID, Claim: turn.Claim, ContextID: turn.ContextID, SandboxID: turn.SandboxID}
		file := attachments.Attachment{ArtifactID: "report", Revision: i + 1, Name: "report.txt"}
		for _, fresh := range []bool{true, false} {
			inserted, err := sandboxops.NewFileDelivery(origin.db, conversationrecords.NewFileDeliveryReplies(origin.db)).CommitDelivery(t.Context(), target, file, deliveredReceipt(fresh))
			if err != nil || inserted != fresh {
				t.Fatalf("inserted=%t err=%v", inserted, err)
			}
			if inserted {
				origin.ArtifactDelivered(turn, file.Model())
			}
		}
		expectArtifact(t, frames, turn.TurnID, i+1)
	}
	chat.release()
	waitFor(t, "owner drained", s.findQueue(id).Idle)
	for len(frames) > 0 {
		if ev := <-frames; ev.Event == turnqueue.EventArtifact {
			t.Fatal("duplicate delivery")
		}
	}
}

func expectArtifact(t *testing.T, frames <-chan turnqueue.Event, turnID string, revision int) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev, ok := <-frames:
			if !ok {
				t.Fatal("subscription closed")
			}
			if ev.Event != turnqueue.EventArtifact {
				continue
			}
			data, ok := ev.Payload["file"].(map[string]any)
			if !ok || ev.Payload["userMsgId"] != turnID || data["revision"] != float64(revision) {
				t.Fatalf("unexpected delivery %+v", ev)
			}
			return
		case <-deadline:
			t.Fatal("no live artifact while the turn was running")
		}
	}
}
