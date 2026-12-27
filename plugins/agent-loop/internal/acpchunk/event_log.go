package acpchunk

import (
	"encoding/json"
	"strings"
)

// EventLog keeps every ACP frame of a turn for its saved reply and the
// live snapshot, with consecutive text chunks of one run folded into one
// frame. Every other frame is kept as sent.
type EventLog struct {
	frames []json.RawMessage
	run    string
	last   int
	text   strings.Builder
}

// Add projects a confirmed frame into history. Only this projection may
// discard a text chunk's transport position. Replay still needs every frame.
func (l *EventLog) Add(raw json.RawMessage) {
	top, _ := object(raw)
	var position int
	if seq, numbered := top["turnSeq"]; numbered && json.Unmarshal(seq, &position) == nil && position > 0 {
		delete(top, "turnSeq")
	}
	run, text, ok := split(top)
	if !ok {
		l.flush()
		l.frames = append(l.frames, append(json.RawMessage(nil), raw...))
		return
	}
	contiguous := l.last == 0 && position == 0 || l.last > 0 && position == l.last+1
	if run != l.run || !contiguous {
		l.flush()
		l.run = run
	}
	l.last = position
	l.text.WriteString(text)
}

// Empty reports whether no frame was kept.
func (l *EventLog) Empty() bool {
	return len(l.frames) == 0 && l.run == ""
}

// Frames returns a copy of the kept frames, including the open text run.
func (l *EventLog) Frames() []json.RawMessage {
	if l.Empty() {
		return nil
	}
	out := make([]json.RawMessage, 0, len(l.frames))
	for _, f := range l.frames {
		out = append(out, append(json.RawMessage(nil), f...))
	}
	if l.run != "" {
		out = append(out, Join(l.run, l.text.String()))
	}
	return out
}

func (l *EventLog) flush() {
	if l.run != "" {
		l.frames = append(l.frames, Join(l.run, l.text.String()))
		l.run = ""
		l.text.Reset()
	}
}
