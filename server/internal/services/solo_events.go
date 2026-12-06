package services

import (
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/internal/acpchunk"
)

// soloEventLog keeps every ACP frame of a turn for its saved reply and the
// live snapshot, with consecutive text chunks of one run folded into one
// frame. Every other frame is kept as sent.
type soloEventLog struct {
	frames []json.RawMessage
	run    string
	text   strings.Builder
}

// Add keeps one frame as the bridge sent it.
func (l *soloEventLog) Add(raw json.RawMessage) {
	run, text, ok := acpchunk.Split(raw)
	if !ok {
		l.flush()
		l.frames = append(l.frames, append(json.RawMessage(nil), raw...))
		return
	}
	if run != l.run {
		l.flush()
		l.run = run
	}
	l.text.WriteString(text)
}

// Empty reports whether no frame was kept.
func (l *soloEventLog) Empty() bool {
	return len(l.frames) == 0 && l.run == ""
}

// Frames returns a copy of the kept frames, including the open text run.
func (l *soloEventLog) Frames() []json.RawMessage {
	if l.Empty() {
		return nil
	}
	out := make([]json.RawMessage, 0, len(l.frames)+1)
	for _, f := range l.frames {
		out = append(out, append(json.RawMessage(nil), f...))
	}
	if l.run != "" {
		out = append(out, acpchunk.Join(l.run, l.text.String()))
	}
	return out
}

func (l *soloEventLog) flush() {
	if l.run != "" {
		l.frames = append(l.frames, acpchunk.Join(l.run, l.text.String()))
		l.run = ""
		l.text.Reset()
	}
}

// foldSoloEvents folds a saved reply's frames. Replies saved before turns
// were folded carry every chunk as its own frame.
func foldSoloEvents(events []json.RawMessage) []json.RawMessage {
	var l soloEventLog
	for _, raw := range events {
		l.Add(raw)
	}
	return l.Frames()
}
