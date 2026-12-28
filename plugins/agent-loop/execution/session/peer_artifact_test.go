package session

import (
	"fmt"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

func TestPeerArtifactStreamsOnceBeforeCompletion(t *testing.T) {
	plugintest.Requires(t, "artifact")
	chat := newGateChat(true)
	defer chat.release()
	s, id := startSteerOn(t, turnFixture(t, 3, t.TempDir()), chat)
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
	var delivered []attachments.ArtifactAttachment
	for i, origin := range []*Service{peer, s} {
		turn, err := origin.CurrentConversationTurn(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		provider := sessionArtifacts(t, origin)
		fileID, err := provider.Service.Save(attachments.WithTurn(t.Context(), turn.TurnID), id, "report.txt", "text", fmt.Sprint(i))
		if err != nil {
			t.Fatal(err)
		}
		send := func(operation string) attachments.ArtifactAttachment {
			t.Helper()
			file, err := provider.Delivery.SendExisting(t.Context(), id, attachments.FileRef{ID: fileID, Revision: i + 1}, operation, "report")
			if err != nil || file.Revision != i+1 || file.DeliveryID == "" {
				t.Fatalf("file=%+v err=%v", file, err)
			}
			return file
		}
		first := send(fmt.Sprint(i))
		if retry := send(fmt.Sprint(i)); retry != first {
			t.Fatalf("retry changed delivery: %+v vs %+v", retry, first)
		}
		expectArtifact(t, frames, turn.TurnID, first)
		delivered = append(delivered, first)
		if i == 1 {
			second := send("separate")
			if second.DeliveryID == first.DeliveryID || second.ArtifactID != first.ArtifactID || second.Caption != first.Caption {
				t.Fatalf("independent delivery: %+v vs %+v", second, first)
			}
			expectArtifact(t, frames, turn.TurnID, second)
			delivered = append(delivered, second)
		}
	}
	chat.release()
	waitFor(t, "owner drained", s.findQueue(id).Idle)
	page, err := s.MessagePage(id, "alice", "", 20)
	if err != nil || len(page.Messages) != 2 || len(page.Messages[1].Files) != len(delivered) {
		t.Fatalf("unexpected history: %+v (%v)", page.Messages, err)
	}
	for i, want := range delivered {
		if got := page.Messages[1].Files[i].Model(); got != want {
			t.Fatalf("delivery %d in history: %+v, want %+v", i, got, want)
		}
	}
	for len(frames) > 0 {
		if ev := <-frames; ev.Event == turnqueue.EventArtifact {
			t.Fatal("duplicate delivery")
		}
	}
}

func expectArtifact(t *testing.T, frames <-chan turnqueue.Event, turnID string, file attachments.ArtifactAttachment) {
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
			if !ok || ev.Payload["userMsgId"] != turnID || data["revision"] != float64(file.Revision) || data["deliveryId"] != file.DeliveryID {
				t.Fatalf("unexpected delivery %+v", ev)
			}
			return
		case <-deadline:
			t.Fatal("no live artifact while the turn was running")
		}
	}
}
