package session

import (
	"testing"
	"time"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

func TestArtifactWriteScopeAndIdleEvent(t *testing.T) {
	s, private, shared := sharedChatFixture(t)
	ctx := t.Context()
	for _, pair := range [][2]string{{private.ID, "alice"}, {shared.ID, "bob"}, {shared.ID, "alice"}} {
		scope, err := s.ArtifactWriteScope(ctx, pair[0], pair[1])
		if err != nil || scope.SessionID != pair[0] || scope.TurnID != "" {
			t.Fatalf("scope %v: %+v, %v", pair, scope, err)
		}
	}
	for _, pair := range [][2]string{{private.ID, "bob"}, {shared.ID, "outsider"}, {shared.ID, ""}, {"missing", "alice"}} {
		if _, err := s.ArtifactWriteScope(ctx, pair[0], pair[1]); err == nil {
			t.Fatalf("unexpected access: %v", pair)
		}
	}
	bus := &artifactSignals{}
	store := s.runtime.PendingStore().WithWakeups(bus)
	s.runtime = s.newConversationRuntime(store, turnqueue.NewExecutionRecords(s.db).Interrupted)
	events, stop, err := s.Subscribe(shared.ID, "alice", -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	<-events
	s.ArtifactChanged(shared.ID, "art-a", 2)
	if bus.all != "" || bus.peers != "artifact:"+shared.ID {
		t.Fatalf("local publish must only be forwarded to peers: %+v", bus)
	}
	select {
	case e := <-events:
		if e.Event != turnqueue.EventArtifact || e.Payload["artifactId"] != "art-a" || e.Payload["action"] != "changed" || e.Payload["artifactRevision"] != 2 || e.Payload["userMsgId"] != nil {
			t.Fatalf("unexpected notification: %v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("missing artifact notification")
	}
	grantProjectChat(t, s, shared.ProjectID, false)
	if _, err := s.ArtifactWriteScope(ctx, shared.ID, "bob"); err == nil {
		t.Fatal("revoked member could edit")
	}
}

type artifactSignals struct {
	all, peers string
}

func (h *artifactSignals) Notify(key string)                      { h.all = key }
func (h *artifactSignals) NotifyPeers(key string)                 { h.peers = key }
func (h *artifactSignals) Watch(string) (<-chan struct{}, func()) { return nil, func() {} }
