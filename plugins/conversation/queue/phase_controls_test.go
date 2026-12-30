package turnqueue

import (
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

func TestPeerSteerReadinessTracksActiveLease(t *testing.T) {
	testQueueStores(t, verifyPeerSteerReadiness)
}

func verifyPeerSteerReadiness(t *testing.T, db *gorm.DB) {
	t.Helper()
	const key = "chat"
	archive := &deltaArchive{frames: make(map[int][]byte)}
	owner := NewPendingStore(db).WithDeltas(archive).Fenced()
	peer := NewPendingStore(db).WithDeltas(archive).Fenced()
	initial := executionHead("owner")
	if err := owner.Save(key, initial); err != nil {
		t.Fatal(err)
	}
	other := NewPendingStore(db).Fenced()
	if err := other.Save("other", []PendingTurn{{ID: "second", Started: true, Payload: []byte(`{"ID":"second","Claim":"other"}`)}}); err != nil {
		t.Fatal(err)
	}
	check := func(want bool) {
		t.Helper()
		got, err := peer.Depths(t.Context(), []string{key, "other", "empty"})
		if err != nil || len(got) != 2 || got[key] != (Depth{Busy: true, Steerable: want}) || got["other"] != (Depth{Busy: true}) {
			t.Fatalf("peer depths = %+v, err = %v, want readiness %t only on %s", got, err, want, key)
		}
	}
	writer := NewStream(16)
	writer.Bind(owner, key)
	writer.Session(EventTurnBegin, nil, KeepBegin)
	check(false)
	ready := map[string]any{"phase": "running", "steerable": true}
	writer.Session("phase", ready, KeepPhase)
	check(true)
	first := textFrame("reply", "first")
	if !writer.PublishDelta("turn", first, 1) {
		t.Fatal("could not publish first position")
	}
	writer.Session("phase", map[string]any{"phase": "preparing", "steerable": false}, KeepPhase)
	check(false)
	writer.Session("phase", ready, KeepPhase)
	check(true)

	if err := execution(db, key).UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	check(false)
	peer.Expect(initial)
	if err := peer.Save(key, executionHead("next")); err != nil {
		t.Fatal(err)
	}
	// The same turn is now leased again but the old phase cannot authorize it.
	check(false)
	next := NewStream(16)
	next.Bind(peer, key)
	next.Session(EventTurnBegin, map[string]any{"phase": "preparing", "steerable": false}, KeepBegin)
	seq, events, err := next.TurnPrefix(t.Context(), "turn")
	if err != nil || seq != 1 || len(events) != 1 || string(events[0]) != string(first) {
		t.Fatalf("unexpected prefix after control changes: seq=%d events=%s err=%v", seq, events, err)
	}
	sub, stop := next.Subscribe(deltaHead, next.LastSeq())
	defer stop()
	if frame := <-sub; frame.Epoch != 2 || frame.Payload["steerable"] != false {
		t.Fatalf("peer reused old controls: %+v", frame)
	}
	next.Session("phase", ready, KeepPhase)
	check(true)
}

func TestPeerSteerReadinessRejectsCorruptPhase(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	owner := NewPendingStore(db).Fenced()
	if err := owner.Save("chat", executionHead("owner")); err != nil {
		t.Fatal(err)
	}
	frame := turnqueueschema.ChatStreamFrame{SessionID: "chat", Cursor: 1, Kind: int(KeepPhase), Body: []byte("invalid")}
	if err := db.Create(&frame).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := NewPendingStore(db).Depths(t.Context(), []string{"chat"}); err == nil || got != nil {
		t.Fatalf("returned a partial projection after corrupt phase: %+v, %v", got, err)
	}
}
