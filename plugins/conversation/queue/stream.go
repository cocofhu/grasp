package turnqueue

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

// Stream frame types.
const (
	FrameSession = "session"
	FrameAcp     = "acp"
)

// DefaultStreamBuffer caps the frames a non-folding stream keeps for
// replaying the active turn, and sizes each subscriber's live buffer.
const DefaultStreamBuffer = 2048

// subscriberGrace bounds a slow subscriber’s delay per delivery.
const subscriberGrace = 3 * time.Second

// Event is one frame of a chat stream.
type Event struct {
	// Journal metadata. The active snapshot and turn begin expose the execution epoch.
	Epoch    int64  `json:",omitempty"`
	TurnID   string `json:",omitempty"`
	Position int    `json:",omitempty"`
	// Delta references a worker frame. Tail survives terminal compaction.
	Delta     bool `json:",omitempty"`
	Tail      int  `json:",omitempty"`
	Continued bool `json:",omitempty"`
	// Final asks the transport to finish this write before it closes.
	Final bool
	Seq   int
	// Type is FrameSession (control frame) or FrameAcp (raw ACP frame in Data).
	Type    string
	Event   string
	Data    json.RawMessage
	Payload map[string]any
}

// Frame renders the event for a WebSocket client.
func (e Event) Frame() map[string]any {
	out := map[string]any{"type": e.Type, "seq": e.Seq}
	if e.Type == FrameAcp {
		if e.Delta {
			out["userMsgId"], out["turnSeq"] = e.TurnID, e.Position
		}
		out["data"] = e.Data
		return out
	}
	for k, v := range e.Payload {
		out[k] = v
	}
	out["event"] = e.Event
	if (e.Event == EventTurnBegin || e.Event == EventQueueState) && e.Epoch > 0 {
		out["executionEpoch"] = e.Epoch
	}
	return out
}

// Keep says what Emit does with the active turn's replay buffer.
type Keep int

const (
	// KeepNone sends the frame live only.
	KeepNone Keep = iota
	// KeepAppend adds the frame to the active turn.
	KeepAppend
	// KeepBegin starts a new turn with this frame.
	KeepBegin
	// KeepEnd sends the frame and clears the turn.
	KeepEnd
	// KeepFinal closes all subscriptions after an irreversible session deletion.
	KeepFinal
	// KeepPhase appends a control frame also needed by snapshots past its cursor.
	// Keep the existing journal kind numbers stable.
	KeepPhase
)

// Stream numbers frames, keeps the active turn for replay and fans frames out
// to subscribers. A subscriber gets a queue_state snapshot, the active turn
// and then live frames, so a reconnecting viewer catches up without gaps.
type Stream struct {
	journal *journal
	// Keep sequence assignment and delivery in the same order. Queue changes,
	// ACP callbacks and terminal events can publish from different goroutines.
	// Keep mu separate so bounded subscriber delivery holds no stream state lock.
	emitMu   sync.Mutex
	mu       sync.Mutex
	max      int
	subs     map[*subscriber]struct{}
	nextSeq  int
	final    *Event
	turn     []turnFrame
	phase    map[string]any
	epoch    int64
	turnID   string
	position int
	fold     TextFolder
}

// TextFolder recognizes ACP frames that only carry text continuing a run, so
// the replay buffer keeps a long turn as a few frames.
type TextFolder interface {
	// Split returns the run a frame continues and its text.
	Split(raw json.RawMessage) (run, text string, ok bool)
	// Join renders text as one frame of run.
	Join(run, text string) json.RawMessage
}

// turnFrame is one replayable frame of the active turn, or a folded run of
// text frames with the seq each part arrived at.
type turnFrame struct {
	ev    Event
	run   string
	parts []textPart
}

type textPart struct {
	seq  int
	text string
}

// NewStream builds a Stream keeping at most max turn frames (0 → default).
func NewStream(max int) *Stream {
	if max <= 0 {
		max = DefaultStreamBuffer
	}
	return &Stream{max: max, subs: map[*subscriber]struct{}{}}
}

// NewFoldingStream builds a Stream that keeps the whole active turn, folding
// text runs with fold; max only sizes each subscriber's live buffer.
func NewFoldingStream(max int, fold TextFolder) *Stream {
	s := NewStream(max)
	s.fold = fold
	return s
}

// Session emits a control frame.
func (s *Stream) Session(event string, payload map[string]any, keep Keep) {
	s.Emit(Event{Type: FrameSession, Event: event, Payload: payload}, keep)
}

// Acp emits a raw ACP frame as part of the active turn.
func (s *Stream) Acp(raw json.RawMessage) {
	s.PublishAcp(raw, 0)
}

// PublishAcp acknowledges a source position only after its journal commit.
func (s *Stream) PublishAcp(raw json.RawMessage, position int) bool {
	return s.emit(Event{Type: FrameAcp, Data: append(json.RawMessage(nil), raw...), Position: position}, KeepAppend)
}

// Emit assigns the next seq and sends ev to every subscriber.
func (s *Stream) Emit(ev Event, keep Keep) { s.emit(ev, keep) }
func (s *Stream) emit(ev Event, keep Keep) bool {
	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	if s.journal != nil {
		return s.publishDurable(ev, keep)
	}
	s.deliver(ev, keep, false)
	return true
}

// deliver runs under emitMu. Only ordered durable events advance a shared
// cursor. Read-side snapshots carry no cursor of their own.
func (s *Stream) deliver(ev Event, keep Keep, durable bool) {
	s.mu.Lock()
	if s.final != nil {
		s.mu.Unlock()
		return
	}
	if durable {
		if ev.Seq >= 0 {
			if ev.Seq < s.nextSeq {
				s.mu.Unlock()
				return
			}
			s.nextSeq = ev.Seq + 1
		}
	} else {
		ev.Seq = s.nextSeq
		s.nextSeq++
	}
	switch keep {
	case KeepBegin:
		if ev.Continued && s.turnID == ev.TurnID && len(s.turn) != 0 {
			s.turn[0].ev.Epoch = ev.Epoch
		} else {
			s.turn = []turnFrame{{ev: ev}}
			s.position = 0
		}
		s.epoch, s.turnID = ev.Epoch, ev.TurnID
		s.phase = ev.Payload
	case KeepAppend, KeepPhase:
		if keep == KeepPhase {
			s.phase = ev.Payload
		}
		if ev.Delta {
			s.position = ev.Position
		}
		s.appendTurnLocked(ev)
	case KeepEnd:
		s.phase = nil
		s.epoch, s.turnID, s.position = 0, "", 0
		s.turn = nil
	case KeepFinal:
		s.phase = nil
		ev.Final = true
		s.epoch, s.turnID, s.position = 0, "", 0
		s.turn = nil
		s.final = &ev
	case KeepNone:
		if ev.Event == EventQueueState {
			s.applyPhaseLocked(ev.Payload)
		}
	}
	subs := make([]*subscriber, 0, len(s.subs))
	for sub := range s.subs {
		subs = append(subs, sub)
	}
	s.mu.Unlock()
	for _, sub := range subs {
		sub.send(ev)
		if keep == KeepFinal {
			sub.close()
		}
	}
}

// Read the same projection for a live queue edit and an incremental
// subscription. A new lease resets it even if the turn ID stays the same.
func (s *Stream) applyPhaseLocked(state map[string]any) {
	active, _ := state["activeItem"].(map[string]any)
	if s.turnID != "" && active["id"] == s.turnID && s.phase["phase"] != nil {
		state["phase"], state["steerable"] = s.phase["phase"], s.phase["steerable"]
	}
}

// Subscribe returns a channel that first carries a queue_state built by head,
// then (when head reports busy) the active turn's frames after afterSeq, then
// live frames. head runs under the stream lock and must not emit. The channel
// closes on a final event or when the returned func is called.
func (s *Stream) Subscribe(head func() (queueState map[string]any, busy bool), afterSeq int) (<-chan Event, func()) {
	s.mu.Lock()
	qs, busy := head()
	snapshot := Event{Seq: s.nextSeq - 1, Type: FrameSession, Event: EventQueueState, Payload: qs}
	var replay []Event
	if busy {
		// Queue edits can advance the snapshot revision past the replayed
		// turn_begin. Bind the epoch to the active item under the same lock
		// as the replay, even for cursors already past turn_begin.
		active, _ := qs["activeItem"].(map[string]any)
		if s.turnID != "" && active["id"] == s.turnID {
			snapshot.Epoch = s.epoch
			qs["turnSeq"] = s.position
			s.applyPhaseLocked(qs)
		}
		replay = s.replayLocked(afterSeq)
	}
	ch := make(chan Event, s.max+16+len(replay))
	sub := &subscriber{ch: ch, grace: subscriberGrace}
	ch <- snapshot
	for _, ev := range replay {
		ch <- ev
	}
	if s.final != nil {
		// Authorization may have raced with deletion. End the subscription
		// immediately, without missing the terminal event.
		ch <- *s.final
		sub.close()
	} else {
		s.subs[sub] = struct{}{}
	}
	s.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.subs, sub)
			s.mu.Unlock()
			sub.close()
		})
	}
}

func (s *Stream) appendTurnLocked(ev Event) {
	if ev.Delta {
		s.turn = append(s.turn, turnFrame{ev: ev})
		return
	}
	if s.fold == nil {
		s.turn = append(s.turn, turnFrame{ev: ev})
		if len(s.turn) > s.max {
			// Keep the first frame (turn_begin) so a replay still opens the turn.
			s.turn = append(s.turn[:1], s.turn[len(s.turn)-s.max+1:]...)
		}
		return
	}
	if ev.Type == FrameAcp {
		if run, text, ok := s.fold.Split(ev.Data); ok {
			part := textPart{seq: ev.Seq, text: text}
			if n := len(s.turn); n > 0 && s.turn[n-1].run == run {
				s.turn[n-1].parts = append(s.turn[n-1].parts, part)
			} else {
				s.turn = append(s.turn, turnFrame{run: run, parts: []textPart{part}})
			}
			return
		}
	}
	s.turn = append(s.turn, turnFrame{ev: ev})
}

// replayLocked lists the active turn after afterSeq. A folded run sends only
// the parts the subscriber has not seen, as one frame at the seq of its last
// part, so a viewer that reconnects mid-run neither repeats nor misses text.
func (s *Stream) replayLocked(afterSeq int) []Event {
	var out []Event
	for _, f := range s.turn {
		if f.run == "" {
			if f.ev.Seq > afterSeq {
				out = append(out, f.ev)
			}
			continue
		}
		var text strings.Builder
		last := -1
		for _, p := range f.parts {
			if p.seq > afterSeq {
				text.WriteString(p.text)
				last = p.seq
			}
		}
		if last >= 0 {
			out = append(out, Event{Seq: last, Type: FrameAcp, Data: s.fold.Join(f.run, text.String())})
		}
	}
	return out
}

// LastSeq is the seq of the most recent frame (-1 before the first).
func (s *Stream) LastSeq() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nextSeq - 1
}

type subscriber struct {
	mu     sync.Mutex
	ch     chan Event
	grace  time.Duration
	closed bool
}

func (s *subscriber) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.ch)
	}
}

func (s *subscriber) send(ev Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	select {
	case s.ch <- ev:
		return
	default:
	}
	select {
	case s.ch <- ev:
	case <-time.After(s.grace):
		log.Warn().Int("seq", ev.Seq).Str("type", ev.Type).Msg("chat stream subscriber too slow; frame skipped and subscription closed")
		// 与 close 共用同一把锁，避免并发发送或重复关闭 channel。
		s.closed = true
		close(s.ch)
	}
}
