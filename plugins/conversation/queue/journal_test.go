package turnqueue

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

func TestStreamAcrossNodes(t *testing.T) {
	testQueueStores(t, func(t *testing.T, db *gorm.DB) {
		const key = "stream"
		a, b := NewPendingStore(db).Fenced(), NewPendingStore(db).Fenced()
		if err := a.Save(key, executionHead("owner")); err != nil {
			t.Fatal(err)
		}
		writer := NewStream(8)
		writer.Bind(a, key)
		writer.Session(EventTurnBegin, map[string]any{"task": "one"}, KeepBegin)
		writer.Acp(json.RawMessage(`{"text":"first"}`))
		after := writer.LastSeq()
		writer.Acp(json.RawMessage(`{"text":"second"}`))
		peer := NewStream(8)
		peer.Bind(b, key)
		if err := peer.CatchUp(t.Context()); err != nil {
			t.Fatal(err)
		}
		frames, stop := peer.Subscribe(func() (map[string]any, bool) { return nil, true }, after)
		defer stop()
		if head := <-frames; head.Seq != after+1 || head.Event != EventQueueState {
			t.Fatalf("head %+v", head)
		}
		if next := <-frames; next.Seq != after+1 || string(next.Data) != `{"text":"second"}` {
			t.Fatalf("replayed %+v", next)
		}
		if err := peer.CatchUp(t.Context()); err != nil || len(frames) != 0 {
			t.Fatalf("duplicate replay: %d %v", len(frames), err)
		}
		if err := a.Relinquish(t.Context(), key, "owner"); err != nil {
			t.Fatal(err)
		}
		if err := writer.journal.append(t.Context(), &Event{}, KeepAppend); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("stale append: %v", err)
		}
		b.Expect(executionHead("owner"))
		if err := b.Save(key, executionHead("replacement")); err != nil {
			t.Fatal(err)
		}
		peer.Session(EventTurnBegin, nil, KeepBegin)
		if next := <-frames; next.Event != EventTurnBegin || next.Seq != after+2 {
			t.Fatalf("new epoch did not advance cursor %+v", next)
		}
		if err := b.Save(key, nil); err != nil {
			t.Fatal(err)
		}
		writer.Session(EventTurnDone, nil, KeepEnd)
		if err := writer.CatchUp(t.Context()); err != nil || writer.LastSeq() != peer.LastSeq() {
			t.Fatalf("old publication: %v", err)
		}
		peer.Session(EventTurnDone, nil, KeepEnd)
		if next := <-frames; next.Event != EventTurnDone || next.Seq != after+3 {
			t.Fatalf("missing terminal %+v", next)
		}
		var count int64
		if err := db.Model(&turnqueueschema.ChatStreamFrame{}).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("compaction: %d %v", count, err)
		}
		if err := DeleteReceipts(db, key); err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&turnqueueschema.ChatStreamFrame{}).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("stream retained: %d %v", count, err)
		}
	})
}

func TestJournalDoesNotAdvanceOnFailure(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := NewPendingStore(db).Fenced()
	stream := NewStream(10)
	stream.Bind(store, "chat")
	stream.Acp(nil)
	if err := store.Save("chat", executionHead("active")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := stream.CatchUp(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	stream.Acp([]byte("invalid"))
	if stream.LastSeq() != -1 {
		t.Fatal("cursor committed before the payload")
	}
	if err := db.Create(&turnqueueschema.ChatStreamFrame{SessionID: "chat", Cursor: 1, Body: []byte("invalid")}).Error; err != nil {
		t.Fatal(err)
	}
	if err := stream.CatchUp(t.Context()); err == nil || stream.LastSeq() != -1 {
		t.Fatalf("corrupt replay %v", err)
	}
}
