package turnqueue

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

func deltaWriter(t *testing.T, db *gorm.DB, d *deltaArchive) (*PendingStore, *Stream) {
	t.Helper()
	owner := NewPendingStore(db).WithDeltas(d).Fenced()
	if err := owner.Save("chat", executionHead("alpha")); err != nil {
		t.Fatal(err)
	}
	s := NewFoldingStream(8, testFolder{})
	s.Bind(owner, "chat")
	s.Session(EventTurnBegin, nil, KeepBegin)
	if s.LastSeq() != 0 {
		t.Fatal("missing initial turn")
	}
	return owner, s
}

func TestDeltaTakeoverAtMissingPosition(t *testing.T) {
	testServerStores(t, verifyDeltaTakeover)
}

func verifyDeltaTakeover(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := t.Context()
	d := &deltaArchive{frames: make(map[int][]byte)}
	a, old := deltaWriter(t, db, d)
	text := textFrame("reply", "乙")
	if old.PublishDelta("", text, 1) || old.PublishDelta("turn", text, 0) || old.PublishDelta("other", text, 1) ||
		old.PublishDelta("turn", text, 2) || old.PublishDelta("turn", []byte("{"), 1) || old.LastSeq() != 0 {
		t.Fatal("accepted an invalid first position")
	}
	for _, pos := range []int{1, 1, 2} {
		if !old.PublishDelta("turn", text, pos) {
			t.Fatalf("position %d not acknowledged", pos)
		}
	}
	old.Session(EventArtifact, nil, KeepAppend)
	if err := a.Relinquish(ctx, "chat", "alpha"); err != nil {
		t.Fatal(err)
	}
	b := NewPendingStore(db).WithDeltas(d).Fenced()
	b.Expect(executionHead("alpha"))
	if err := b.Save("chat", executionHead("bravo")); err != nil {
		t.Fatal(err)
	}
	peer := NewFoldingStream(8, testFolder{})
	peer.Bind(b, "chat")
	missing := d.frames[2]
	delete(d.frames, 2)
	// The new epoch commits after the file, but its observer must first
	// reconstruct both positions from the previous lease.
	if peer.emit(Event{Type: FrameSession, Event: EventTurnBegin}, KeepBegin) || peer.LastSeq() != 1 {
		t.Fatalf("takeover crossed the hole at 2: %d", peer.LastSeq())
	}
	if n, prefix, err := peer.TurnPrefix(ctx, "turn"); !errors.Is(err, errDeltaGap) || n != 0 || prefix != nil {
		t.Fatalf("offered an incomplete prefix: %d %q %v", n, prefix, err)
	}
	ch, stop := peer.Subscribe(deltaHead, 1)
	defer stop()
	if snap := drain(t, ch, 1)[0]; snap.Epoch != 1 || snap.Seq != 1 || snap.Frame()["turnSeq"] != 1 || len(ch) != 0 {
		t.Fatalf("snapshot advanced across hole: %+v", snap)
	}
	if peer.PublishDelta("turn", text, 3) || old.PublishDelta("turn", text, 3) || old.emit(Event{Event: EventTurnDone}, KeepEnd) {
		t.Fatal("accepted a gap or an expired writer")
	}
	d.frames[2] = missing
	verifyDeltaResume(t, peer, ch, text)
	if !slices.Equal(d.writes, []int{1, 2, 3}) {
		t.Fatalf("duplicate or stale writes: %v", d.writes)
	}
}

func verifyDeltaResume(t *testing.T, s *Stream, live <-chan Event, text json.RawMessage) {
	t.Helper()
	n, prefix, err := s.TurnPrefix(t.Context(), "turn")
	if err != nil || n != 2 || len(prefix) != 2 || !bytes.Equal(prefix[0], text) || !bytes.Equal(prefix[1], text) {
		t.Fatalf("lost repeated fragments: %d %q %v", n, prefix, err)
	}
	got := drain(t, live, 3)
	if got[0].Position != 2 || got[0].Seq != 2 || got[1].Event != EventArtifact || got[1].Seq != 3 ||
		!got[2].Continued || got[2].Epoch != 2 || got[2].Seq != 4 {
		t.Fatalf("takeover order: %+v", got)
	}
	if n, data, err := s.TurnPrefix(t.Context(), "other"); err != nil || n != 0 || data != nil {
		t.Fatalf("foreign prefix: %d %q %v", n, data, err)
	}
	if !s.PublishDelta("turn", text, 2) || s.LastSeq() != 4 || len(live) != 0 {
		t.Fatal("duplicate delivery after takeover")
	}
	tool := json.RawMessage(`{"type":"tool_call","id":"only"}`)
	if !s.PublishDelta("turn", tool, 3) {
		t.Fatal("did not resume from position 2")
	}
	frame := drain(t, live, 1)[0]
	if frame.Seq != 5 || frame.Epoch != 2 || frame.Frame()["userMsgId"] != "turn" || frame.Frame()["turnSeq"] != 3 || !bytes.Equal(frame.Data, tool) {
		t.Fatalf("wrong resumed tool: %+v", frame)
	}
	replay, stop := s.Subscribe(deltaHead, 3)
	defer stop()
	recent := drain(t, replay, 2)
	if recent[0].Epoch != 2 || recent[0].Frame()["turnSeq"] != 3 || recent[1].Seq != 5 || !bytes.Equal(recent[1].Data, tool) || len(replay) != 0 {
		t.Fatalf("wrong resumed subscription: %+v", recent)
	}
}

func TestDeltaLostCommitReply(t *testing.T) {
	testServerStores(t, func(t *testing.T, db *gorm.DB) {
		d := &deltaArchive{frames: make(map[int][]byte)}
		owner, s := deltaWriter(t, db, d)
		conn, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		uncertain := db.Session(&gorm.Session{NewDB: true, Context: t.Context()})
		uncertain.Statement.ConnPool = &lostAckPool{DB: conn}
		owner.db = uncertain
		text := textFrame("reply", "once")
		if s.PublishDelta("turn", text, 1) || s.LastSeq() != 0 {
			t.Fatal("acknowledged before confirming commit")
		}
		owner.db = db
		blocked := true
		if err := db.Callback().Query().Before("gorm:query").Register("fail_receipt_read", func(tx *gorm.DB) {
			if blocked && tx.Statement.Table == "chat_stream_frames" {
				_ = tx.AddError(errors.New("receipt unavailable"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		if s.PublishDelta("turn", text, 1) || s.LastSeq() != 0 {
			t.Fatal("acknowledged an unreadable receipt")
		}
		blocked = false
		if !s.PublishDelta("turn", text, 1) || s.LastSeq() != 1 || !slices.Equal(d.writes, []int{1}) {
			t.Fatalf("retry rewrote the committed delta: %v", d.writes)
		}
		var rows []turnqueueschema.ChatStreamFrame
		if err := db.Where("session_id = ?", "chat").Order(clause.OrderByColumn{Column: clause.Column{Name: "cursor"}}).Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		var ref Event
		if len(rows) != 2 || json.Unmarshal(rows[1].Body, &ref) != nil || !ref.Delta || ref.Position != 1 || !bytes.Equal(ref.Data, []byte("null")) {
			t.Fatalf("expected one body-free reference: %+v", rows)
		}
	})
}

func TestDeltaLocalReplayRequiresOriginalWriter(t *testing.T) {
	testServerStores(t, func(t *testing.T, db *gorm.DB) {
		owner, s := deltaWriter(t, db, &deltaArchive{})
		chunk := Event{Type: FrameAcp, Delta: true, TurnID: "turn", Position: 1, Data: textFrame("reply", "local")}
		// Stop after commit, before the writer has published its local copy.
		if err := s.journal.append(t.Context(), &chunk, KeepAppend); err != nil {
			t.Fatal(err)
		}
		peer := NewStream(8)
		peer.Bind(owner, "chat")
		if err := peer.CatchUp(t.Context()); !errors.Is(err, errDeltaGap) || peer.LastSeq() != 0 {
			t.Fatalf("invented missing local data: %d %v", peer.LastSeq(), err)
		}
		n, prefix, err := s.TurnPrefix(t.Context(), "turn")
		if err != nil || n != 1 || len(prefix) != 1 || !bytes.Equal(prefix[0], chunk.Data) || s.LastSeq() != 1 {
			t.Fatalf("could not reconcile local commit: %d %q %v", n, prefix, err)
		}
	})
}

// A retry of turn_begin must keep the prior journal. Even a complete
// temporary archive is insufficient evidence when a SQL reference is missing.
func TestDeltaInterruptedBeginCannotCompactGap(t *testing.T) {
	testServerStores(t, verifyInterruptedDeltaBegin)
}

func verifyInterruptedDeltaBegin(t *testing.T, db *gorm.DB) {
	t.Helper()
	d := &deltaArchive{frames: make(map[int][]byte)}
	owner, s := deltaWriter(t, db, d)
	text := textFrame("reply", "same")
	for pos := 1; pos <= 3; pos++ {
		if !s.PublishDelta("turn", text, pos) {
			t.Fatalf("could not publish %d", pos)
		}
	}
	var begin, middle turnqueueschema.ChatStreamFrame
	for cursor, dst := range map[int]*turnqueueschema.ChatStreamFrame{1: &begin, 3: &middle} {
		if err := db.Where(map[string]any{"session_id": "chat", "cursor": cursor}).Take(dst).Error; err != nil {
			t.Fatal(err)
		}
	}
	original := bytes.Clone(begin.Body)
	if err := db.Model(&begin).UpdateColumn("body", []byte("{")).Error; err != nil {
		t.Fatal(err)
	}
	retry := NewStream(8)
	retry.Bind(owner, "chat")
	if retry.emit(Event{Type: FrameSession, Event: EventTurnBegin}, KeepBegin) || retry.LastSeq() != -1 {
		t.Fatal("overwrote an unreadable begin")
	}
	if err := db.Model(&begin).UpdateColumn("body", original).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&middle).Error; err != nil {
		t.Fatal(err)
	}
	if retry.PublishDelta("turn", text, 1) || retry.LastSeq() != 0 || len(d.reads) != 0 {
		t.Fatal("read through a missing reference while restoring begin")
	}
	if err := owner.Save("chat", nil); err != nil {
		t.Fatal(err)
	}
	if retry.emit(Event{Type: FrameSession, Event: EventTurnDone}, KeepEnd) || retry.LastSeq() != 0 {
		t.Fatal("compacted across the missing reference")
	}
	if err := db.Create(&middle).Error; err != nil {
		t.Fatal(err)
	}
	if !retry.emit(Event{Type: FrameSession, Event: EventTurnDone}, KeepEnd) || retry.LastSeq() != 5 {
		t.Fatalf("did not finish repaired journal: %d", retry.LastSeq())
	}
	if !slices.Equal(d.reads, [][2]int{{1, 3}}) || !slices.Equal(d.writes, []int{1, 2, 3}) {
		t.Fatalf("reconstructed the wrong range: reads=%v writes=%v", d.reads, d.writes)
	}
}

// The local stream may still have the previous prefix when ownership
// changes. Check every write against the current execution under its lock.
func TestDeltaStaleExecutionCannotAdvance(t *testing.T) {
	testServerStores(t, verifyDeltaFence)
}

func verifyDeltaFence(t *testing.T, db *gorm.DB) {
	t.Helper()
	d := &deltaArchive{frames: make(map[int][]byte)}
	owner, s := deltaWriter(t, db, d)
	text := textFrame("reply", "first")
	if !s.PublishDelta("turn", text, 1) {
		t.Fatal("missing initial delta")
	}
	assertFenced := func(state string) {
		t.Helper()
		if s.PublishDelta("turn", text, 2) || s.LastSeq() != 1 || !slices.Equal(d.writes, []int{1}) {
			t.Fatalf("%s: staged a stale delta, writes=%v cursor=%d", state, d.writes, s.LastSeq())
		}
		if err := owner.Save("chat", executionHead("alpha")); !errors.Is(err, ErrQueueReplaced) {
			t.Fatalf("%s: stale writer renewed activation: %v", state, err)
		}
	}
	for _, state := range []struct {
		turn   string
		claim  any
		reason string
	}{
		{"other", "alpha", "different turn"},
		{"turn", "next", "replacement claim"},
		{"turn", nil, "retired claim"},
	} {
		if err := execution(db, "chat").Updates(map[string]any{"turn_id": state.turn, "claim": state.claim}).Error; err != nil {
			t.Fatal(err)
		}
		assertFenced(state.reason)
	}
	if err := db.Where("session_id = ?", "chat").Delete(&turnqueueschema.ChatExecution{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := GuardInterrupted(db, "chat", "turn", "alpha"); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("missing lease authorized interruption: %v", err)
	}
	assertFenced("missing execution")
	peer := NewStream(8)
	peer.Bind(owner, "chat")
	n, prefix, err := peer.TurnPrefix(t.Context(), "turn")
	if err != nil || n != 1 || len(prefix) != 1 || !bytes.Equal(prefix[0], text) {
		t.Fatalf("stale writes replaced the committed prefix: %d %q %v", n, prefix, err)
	}
}
