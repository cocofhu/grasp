package session

import (
	"fmt"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
)

func TestPeerArtifactStreamsOnceBeforeCompletion(t *testing.T) {
	plugintest.Requires(t, "artifact")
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
		turn, err := origin.CurrentConversationTurn(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		provider := plugintest.Assemble(t, origin.db).Artifacts
		files := provider.Delivery(attachments.DeliveryOptions{
			Replies: conversationrecords.NewFileDeliveryReplies(origin.db), CurrentTurn: origin.CurrentConversationTurn, NotifySession: origin.NotifySession,
		})
		fileID, err := provider.Service.Save(attachments.WithTurn(t.Context(), turn.TurnID), id, "report.txt", "text", fmt.Sprint(i))
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			file, err := files.SendExisting(t.Context(), id, fileID, i+1, "report")
			if err != nil || file.Revision != i+1 {
				t.Fatalf("file=%+v err=%v", file, err)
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
