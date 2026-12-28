package turnqueue

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

// Keep the serialized envelopes separate from the SQL references. A missing
// slot can return a short batch with or without a storage error.
type deltaArchive struct {
	frames map[int][]byte
	reads  [][2]int
	writes []int
	err    error
}

func (d *deltaArchive) Enabled() bool { return d.frames != nil }

func (d *deltaArchive) PutDelta(_ context.Context, key, turn string, pos int, body []byte) error {
	if key != "chat" || turn != "turn" {
		return errors.New("unexpected delta destination")
	}
	d.writes = append(d.writes, pos)
	d.frames[pos] = slices.Clone(body)
	return nil
}

func (d *deltaArchive) ReadDeltas(_ context.Context, key, turn string, first, last int) ([][]byte, error) {
	if key != "chat" || turn != "turn" {
		return nil, errors.New("unexpected delta source")
	}
	d.reads = append(d.reads, [2]int{first, last})
	var out [][]byte
	for i := first; i <= last; i++ {
		body := d.frames[i]
		if body == nil {
			return out, d.err
		}
		out = append(out, body)
	}
	return out, nil
}

func deltaBytes(t *testing.T, ev Event) []byte {
	t.Helper()
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func deltaReference(t *testing.T, ev Event, keep Keep) turnqueueschema.ChatStreamFrame {
	t.Helper()
	cursor := int64(ev.Seq + 1)
	ev.Data, ev.Seq = nil, 0
	return turnqueueschema.ChatStreamFrame{SessionID: "chat", Cursor: cursor, Body: deltaBytes(t, ev), Kind: int(keep)}
}

func deltaReader(d *deltaArchive) *Stream {
	s := NewStream(300)
	s.Emit(Event{Type: FrameSession, Event: EventTurnBegin, TurnID: "turn", Epoch: 2}, KeepBegin)
	s.journal = &journal{store: NewPendingStore(nil).WithDeltas(d), key: "chat"}
	return s
}

func deltaHead() (map[string]any, bool) {
	return map[string]any{"activeItem": map[string]any{"id": "turn"}}, true
}

func TestDeltaReferenceFailuresHoldBackControl(t *testing.T) {
	first := Event{Delta: true, Type: FrameAcp, Epoch: 2, TurnID: "turn", Seq: 1, Position: 1, Data: textFrame("reply", "乙")}
	second := first
	second.Seq, second.Position = 2, 2
	file := Event{Seq: 3, Type: FrameSession, Event: EventArtifact, TurnID: "turn"}
	readFailure := errors.New("lost read")
	alter := func(change func(*Event)) []byte {
		ev := second
		change(&ev)
		return deltaBytes(t, ev)
	}
	rows := []turnqueueschema.ChatStreamFrame{
		deltaReference(t, first, KeepAppend),
		deltaReference(t, second, KeepAppend),
		deltaReference(t, file, KeepAppend),
	}
	for _, tc := range []struct {
		name string
		data []byte
		err  error
	}{
		{"short batch", nil, nil},
		{"read failure after prefix", nil, readFailure},
		{"invalid envelope", []byte("{"), nil},
		{"repeated position", deltaBytes(t, first), nil},
		{"expired epoch", alter(func(e *Event) { e.Epoch-- }), nil},
		{"other turn", alter(func(e *Event) { e.TurnID = "other" }), nil},
		{"wrong cursor", alter(func(e *Event) { e.Seq++ }), nil},
		{"out of order", alter(func(e *Event) { e.Position++ }), nil},
		{"control in delta slot", alter(func(e *Event) { e.Type = FrameSession }), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &deltaArchive{frames: map[int][]byte{1: deltaBytes(t, first), 2: tc.data}, err: tc.err}
			s := deltaReader(d)
			ch, stop := s.Subscribe(deltaHead, 0)
			defer stop()
			want := errDeltaGap
			if tc.err != nil {
				want = tc.err
			}
			if err := s.replayRows(t.Context(), rows, nil); !errors.Is(err, want) || s.LastSeq() != 1 {
				t.Fatalf("accepted unreadable suffix: cursor=%d err=%v", s.LastSeq(), err)
			}
			if got := drain(t, ch, 2); got[0].Event != EventQueueState || got[1].Position != 1 || len(ch) != 0 {
				t.Fatalf("unexpected prefix: %+v, buffered=%d", got, len(ch))
			}
			d.frames[2] = deltaBytes(t, second)
			if err := s.replayRows(t.Context(), rows[1:], nil); err != nil {
				t.Fatal(err)
			}
			// A repeated control row must not be sent again after the repair.
			if err := s.replayRows(t.Context(), rows[2:], nil); err != nil {
				t.Fatal(err)
			}
			got := drain(t, ch, 2)
			if got[0].Position != 2 || got[1].Event != EventArtifact || s.LastSeq() != 3 || len(ch) != 0 {
				t.Fatalf("repair did not precede delivery: %+v", got)
			}
			if !slices.Equal(d.reads, [][2]int{{1, 2}, {2, 2}}) {
				t.Fatalf("reread confirmed positions: %v", d.reads)
			}
		})
	}
}

// The terminal row has replaced all references. An active subscriber must
// still receive the missing tail with its original (non-positional) WS seq.
func TestDeltaCompactedTail(t *testing.T) {
	d := &deltaArchive{frames: make(map[int][]byte)}
	s := deltaReader(d)
	live, stop := s.Subscribe(deltaHead, 0)
	defer stop()
	for pos := 1; pos <= 258; pos++ {
		d.frames[pos] = deltaBytes(t, Event{Type: FrameAcp, Delta: true, TurnID: "turn", Seq: pos + 1, Position: pos, Data: textFrame("reply", "乙")})
	}
	end := Event{Type: FrameSession, Event: EventTurnDone, TurnID: "turn", Seq: 260, Tail: 258}
	rows := []turnqueueschema.ChatStreamFrame{deltaReference(t, end, KeepEnd)}
	saved := d.frames[257]
	delete(d.frames, 257)
	d.err = errors.New("tail unavailable")
	if err := s.replayRows(t.Context(), rows, nil); !errors.Is(err, d.err) || s.LastSeq() != 257 {
		t.Fatalf("tail error: cursor=%d err=%v", s.LastSeq(), err)
	}
	if !slices.Equal(d.reads, [][2]int{{1, 256}, {257, 258}}) {
		t.Fatalf("unexpected tail reads: %v", d.reads)
	}
	for i, ev := range drain(t, live, 257) {
		if i > 0 && (ev.Position != i || ev.Seq != i+1) {
			t.Fatalf("frame %d: %+v", i, ev)
		}
	}
	late, leave := s.Subscribe(deltaHead, 256)
	defer leave()
	if got := drain(t, late, 2); got[0].Frame()["turnSeq"] != 256 || got[0].Seq != 257 || got[1].Position != 256 {
		t.Fatalf("resume during compaction: %+v", got)
	}
	d.err = nil
	for _, invalid := range [][]byte{nil, d.frames[258], deltaBytes(t, end)} {
		d.frames[257] = invalid
		if err := s.replayRows(t.Context(), rows, nil); !errors.Is(err, errDeltaGap) || s.LastSeq() != 257 || len(live)+len(late) != 0 {
			t.Fatalf("terminal crossed missing position: cursor=%d err=%v", s.LastSeq(), err)
		}
	}
	d.frames[257] = saved
	if err := s.replayRows(t.Context(), rows, nil); err != nil {
		t.Fatal(err)
	}
	s.Session(EventQueueState, map[string]any{"sessionDeleted": true}, KeepFinal)
	for _, ch := range []<-chan Event{live, late} {
		got := drain(t, ch, 4)
		if got[0].Position != 257 || got[0].Seq != 258 || got[1].Position != 258 || got[1].Seq != 259 ||
			got[2].Event != EventTurnDone || got[2].Seq != 260 || !got[3].Final || s.LastSeq() != 260 {
			t.Fatalf("wrong subscriber tail: %+v", got)
		}
		select {
		case _, open := <-ch:
			if open {
				t.Fatal("extra frame after deletion")
			}
		default:
			t.Fatal("subscription outlived deletion")
		}
	}
}

// A bounded, non-folding stream can lose an old frame when a control
// arrives. Neither a missing suffix nor a missing first position is a prefix.
func TestDeltaPrefixRequiresRetainedPositions(t *testing.T) {
	s := NewStream(1)
	body := textFrame("reply", "piece")
	if err := s.CatchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.PublishDelta("turn", body, 1) || s.LastSeq() != -1 {
		t.Fatal("acknowledged a position without a journal")
	}
	s.Emit(Event{Type: FrameSession, TurnID: "turn", Event: EventTurnBegin}, KeepBegin)
	for pos := 1; pos <= 2; pos++ {
		s.Emit(Event{Type: FrameAcp, TurnID: "turn", Delta: true, Data: body, Position: pos}, KeepAppend)
		if pos == 1 {
			s.Session(EventArtifact, nil, KeepAppend)
		}
		n, prefix, err := s.TurnPrefix(t.Context(), "turn")
		if !errors.Is(err, errDeltaGap) || n != 0 || prefix != nil {
			t.Fatalf("reconstructed a truncated turn after %d: %d %q %v", pos, n, prefix, err)
		}
	}
}
