package turnqueue

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

func TestStreamAcrossNodes(t *testing.T) {
	testQueueStores(t, verifyStreamAcrossNodes)
}
func verifyStreamAcrossNodes(t *testing.T, db *gorm.DB) {
	t.Helper()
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

func TestJournalResolvesUnknownCommit(t *testing.T) {
	testQueueStores(t, func(t *testing.T, db *gorm.DB) {
		const key = "ack"
		owner := NewPendingStore(db).Fenced()
		head := executionHead("writer")
		if err := owner.Save(key, head); err != nil {
			t.Fatal(err)
		}
		stream := NewStream(8)
		stream.Bind(owner, key)
		stream.Session(EventTurnBegin, nil, KeepBegin)
		if matched, err := stream.MatchesActivation(t.Context(), head[0]); err != nil || !matched {
			t.Fatalf("match %v %v", matched, err)
		}
		chunk := Event{Type: FrameAcp, Data: json.RawMessage(`{"text":"abc"}`), Position: 1}
		if err := stream.journal.append(t.Context(), &chunk, KeepAppend); err != nil {
			t.Fatal(err)
		}
		// Simulate a lost COMMIT response before local delivery.
		stream.journal.pendingAck = &chunk
		if stream.PublishAcp(json.RawMessage(`{"text":"different"}`), 1) {
			t.Fatal("accepted a conflicting replay")
		}
		if !stream.PublishAcp(chunk.Data, 1) || stream.LastSeq() != 1 {
			t.Fatal("lost or duplicated first chunk")
		}
		chunk.Position, chunk.Seq = 2, 2
		stream.journal.pendingAck = &chunk
		if !stream.PublishAcp(chunk.Data, 2) || stream.LastSeq() != 2 {
			t.Fatal("failed to retry rolled-back chunk")
		}
		if err := owner.Save(key, nil); err != nil {
			t.Fatal(err)
		}
		if matched, err := stream.MatchesActivation(t.Context(), head[0]); err != nil || matched {
			t.Fatalf("stale match %v %v", matched, err)
		}
	})
}

func TestWaitingEditGuardAndSnapshot(t *testing.T) {
	p := NewPendingStore(databasetest.TemporarySQLite(t))
	const key = "waiting"
	queue := []PendingTurn{{ID: "1", Payload: []byte("{}")}, {ID: "2", Payload: []byte("{}")}}
	if err := p.Save(key, queue); err != nil {
		t.Fatal(err)
	}
	denied := errors.New("not writable")
	validate := func([]PendingTurn) error { return nil }
	if _, err := p.EditWaiting(key, queue, EditRemove, []string{"1"}, validate, func(context.Context) error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("guard %v", err)
	}
	if _, err := p.EditWaiting(key, queue, EditReorder, []string{"2", "1"}, func([]PendingTurn) error { return denied }, nil); !errors.Is(err, denied) {
		t.Fatalf("order %v", err)
	}
	if _, err := p.EditWaiting(key, queue, EditReorder, []string{"1", "1"}, validate, nil); !errors.Is(err, ErrDuplicateItemID) {
		t.Fatalf("duplicate %v", err)
	}
	if _, err := p.EditWaiting(key, queue, EditSteer, []string{"1"}, validate, nil); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("steer %v", err)
	}
	next, err := p.EditWaiting(key, queue, EditReorder, []string{"2", "1"}, validate, nil)
	if err != nil || next[0].ID != "2" {
		t.Fatalf("reorder %v %v", next, err)
	}
	if _, err := p.EditWaiting(key, queue, EditRemove, []string{"2"}, validate, nil); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale edit %v", err)
	}
	if _, err := p.EditWaiting(key, next, EditRemove, []string{"1"}, validate, nil); err != nil {
		t.Fatal(err)
	}
}

func TestJournalRestoresMissingBeginBeforeAcknowledgingBody(t *testing.T) {
	for _, failures := range []int{1, 3} {
		db := databasetest.TemporarySQLite(t)
		owner := NewPendingStore(db).Fenced()
		if err := owner.Save("begin", executionHead("writer")); err != nil {
			t.Fatal(err)
		}
		remaining := failures
		err := db.Callback().Create().Before("gorm:create").Register("fail-initial-frames", func(tx *gorm.DB) {
			if _, ok := tx.Statement.Dest.(*turnqueueschema.ChatStreamFrame); ok && remaining > 0 {
				remaining--
				_ = tx.AddError(errors.New("retryable frame failure"))
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		writer := NewStream(8)
		writer.Bind(owner, "begin")
		writer.Session(EventTurnBegin, map[string]any{"sessionGeneration": 71, "revision": 45}, KeepBegin)
		body := json.RawMessage(`{"text":"once"}`)
		if failures > 1 && (writer.PublishAcp(body, 1) || writer.LastSeq() != -1) {
			t.Fatal("acknowledged a body with no durable begin")
		}
		if !writer.PublishAcp(body, 1) || remaining != 0 || writer.LastSeq() != 1 {
			t.Fatal("retry did not publish exactly one begin and one body")
		}
		peer := NewStream(8)
		peer.Bind(NewPendingStore(db).Fenced(), "begin")
		local := Snapshot{SessionGeneration: 4, Revision: 9}
		if err := peer.CatchUpQueue(t.Context(), func() Snapshot { return local }); err != nil {
			t.Fatal(err)
		}
		frames, stop := peer.Subscribe(func() (map[string]any, bool) { return nil, true }, -1)
		if len(frames) != 3 || (<-frames).Event != EventQueueState {
			stop()
			t.Fatal("missing or repeated frame on peer")
		}
		begin, next := <-frames, <-frames
		stop()
		if begin.Event != EventTurnBegin || begin.Payload["sessionGeneration"] != local.SessionGeneration ||
			begin.Payload["revision"] != local.Revision || next.Seq != 1 || string(next.Data) != string(body) {
			t.Fatalf("wrong peer replay: %+v %+v", begin, next)
		}
	}
}

// A failed compaction must leave the old replay readable and its cursor
// reusable, even if the database already accepted the cursor update.
func TestJournalCompactionRollsBackCursor(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	owner := NewPendingStore(db).Fenced()
	const key = "compact"
	if err := owner.Save(key, executionHead("writer")); err != nil {
		t.Fatal(err)
	}
	writer := NewStream(8)
	writer.Bind(owner, key)
	writer.Session(EventTurnBegin, nil, KeepBegin)
	if err := owner.Save(key, nil); err != nil {
		t.Fatal(err)
	}
	fail := errors.New("cannot compact")
	deny := true
	if err := db.Callback().Delete().Before("gorm:delete").Register("fail-compaction", func(tx *gorm.DB) {
		if deny {
			_ = tx.AddError(fail)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := writer.journal.append(t.Context(), &Event{Event: EventTurnDone}, KeepEnd); !errors.Is(err, fail) {
		t.Fatalf("unexpected terminal write: %v", err)
	}
	peer := NewStream(8)
	peer.Bind(NewPendingStore(db).Fenced(), key)
	if err := peer.CatchUp(t.Context()); err != nil || peer.LastSeq() != 0 {
		t.Fatalf("lost replay after failed compaction: %d %v", peer.LastSeq(), err)
	}
	deny = false
	writer.Session(EventTurnDone, nil, KeepEnd)
	if err := peer.CatchUp(t.Context()); err != nil || peer.LastSeq() != 1 {
		t.Fatalf("cursor gap after retry: %d %v", peer.LastSeq(), err)
	}
}

func TestJournalRejectsUnverifiableReceipt(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	owner := NewPendingStore(db).Fenced()
	const key = "unverified"
	head := executionHead("writer")
	if err := owner.Save(key, head); err != nil {
		t.Fatal(err)
	}
	writer := NewStream(8)
	writer.Bind(owner, key)
	writer.Session(EventTurnBegin, nil, KeepBegin)
	chunk := Event{Type: FrameAcp, Data: json.RawMessage(`{"text":"first"}`), Position: 1}
	if err := writer.journal.append(t.Context(), &chunk, KeepAppend); err != nil {
		t.Fatal(err)
	}
	writer.journal.pendingAck = &chunk
	if err := db.Model(&turnqueueschema.ChatStreamFrame{}).Where("session_id = ? AND cursor = ?", key, chunk.Seq+1).
		UpdateColumn("body", []byte("corrupt")).Error; err != nil {
		t.Fatal(err)
	}
	if writer.PublishAcp(chunk.Data, chunk.Position) || writer.LastSeq() != 0 {
		t.Fatal("acknowledged an unreadable receipt")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if ok, err := writer.MatchesActivation(ctx, head[0]); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("matched an unreadable activation: %v %v", ok, err)
	}
	if err := execution(db, key).UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := writer.journal.append(t.Context(), &Event{Position: 2}, KeepAppend); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("expired writer advanced the cursor: %v", err)
	}
}

func TestDeliveryCursorBeforeLocalAppendAndCompaction(t *testing.T) {
	testQueueStores(t, func(t *testing.T, db *gorm.DB) {
		writer := NewPendingStore(db).Fenced()
		const key = "deliveries"
		if err := writer.Save(key, executionHead("owner")); err != nil {
			t.Fatal(err)
		}
		stream := NewStream(8)
		stream.Bind(writer, key)
		stream.Session(EventTurnBegin, nil, KeepBegin)
		ch, stop := stream.Subscribe(func() (map[string]any, bool) { return nil, true }, stream.LastSeq())
		defer stop()
		<-ch
		deliver := func(claim string) error {
			return db.Transaction(func(tx *gorm.DB) error {
				return AppendDeliveryFrame(tx, key, "turn", claim, attachments.ArtifactAttachment{ArtifactID: "file", Revision: 1})
			})
		}
		if err := deliver("lost"); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("stale sender: %v", err)
		}
		for _, done := range []bool{false, true} {
			if err := deliver("owner"); err != nil {
				t.Fatal(err)
			}
			if done {
				if err := writer.Save(key, nil); err != nil {
					t.Fatal(err)
				}
				stream.Session(EventTurnDone, nil, KeepEnd)
			} else {
				stream.Acp(json.RawMessage(`{"text":"next"}`))
			}
			if len(ch) != 2 {
				t.Fatalf("expected two frames, got %d", len(ch))
			}
			first, second := <-ch, <-ch
			if first.Event != EventArtifact || second.Seq != first.Seq+1 || (done && second.Event != EventTurnDone) || (!done && second.Type != FrameAcp) {
				t.Fatalf("out of order %+v %+v", first, second)
			}
		}
	})
}

func TestCommittedBodySurvivesFailedLocalCatchUp(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	writer := NewPendingStore(db).Fenced()
	const key = "retry"
	if err := writer.Save(key, executionHead("owner")); err != nil {
		t.Fatal(err)
	}
	stream := NewStream(8)
	stream.Bind(writer, key)
	stream.Session(EventTurnBegin, nil, KeepBegin)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return AppendDeliveryFrame(tx, key, "turn", "owner", attachments.ArtifactAttachment{ArtifactID: "report", Revision: 1})
	}); err != nil {
		t.Fatal(err)
	}
	failed := false
	if err := db.Callback().Query().Before("gorm:query").Register("fail_once", func(tx *gorm.DB) {
		if !failed && tx.Statement.Table == "chat_stream_frames" {
			failed = true
			_ = tx.AddError(errors.New("read interrupted"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	data := json.RawMessage(`{"text": "before <div> & after"}`)
	if stream.PublishAcp(data, 1) || !failed {
		t.Fatal("expected the first local catch-up to fail")
	}
	if !stream.PublishAcp(data, 1) || stream.LastSeq() != 2 {
		t.Fatalf("retry failed or repeated the body at %d", stream.LastSeq())
	}
	reader := NewStream(8)
	reader.Bind(NewPendingStore(db), key)
	if err := reader.CatchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if reader.LastSeq() != 2 {
		t.Fatalf("repeated committed frame at %d", reader.LastSeq())
	}
	ch, stop := reader.Subscribe(func() (map[string]any, bool) { return nil, true }, 0)
	defer stop()
	<-ch
	if len(ch) != 2 {
		t.Fatalf("replayed %d frames", len(ch))
	}
	first, second := <-ch, <-ch
	var body struct{ Text string }
	if first.Event != EventArtifact || second.Position != 1 || json.Unmarshal(second.Data, &body) != nil || body.Text != "before <div> & after" {
		t.Fatalf("unexpected replay %+v %+v", first, second)
	}
}

func TestJournalReconcilesLostBeginReply(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	owner := NewPendingStore(db).Fenced()
	const key = "lost-begin"
	if err := owner.Save(key, executionHead("writer")); err != nil {
		t.Fatal(err)
	}
	stream := NewStream(8)
	stream.Bind(owner, key)
	begin := Event{Type: FrameSession, Event: EventTurnBegin}
	if err := stream.journal.append(t.Context(), &begin, KeepBegin); err != nil {
		t.Fatal(err)
	}
	stream.journal.pendingAck = &begin
	stream.Session(EventTurnBegin, nil, KeepBegin)
	if stream.LastSeq() != 0 || stream.journal.pendingAck != nil {
		t.Fatalf("begin was lost or repeated at %d", stream.LastSeq())
	}
}
