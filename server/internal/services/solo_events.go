package services

import (
	"bytes"
	"encoding/json"
	"strings"
)

// A turn's saved frames are bounded by their chunk text, not their count: a
// long turn streams tens of thousands of few-token chunks. Vars so tests can
// shrink them.
var (
	// soloMaxEventText caps the thought and reply text kept per turn.
	soloMaxEventText = 8 << 20
	// soloMaxEventFrames caps the other session updates (tool calls, plans)
	// kept per turn.
	soloMaxEventFrames = 20000
)

// soloEventsTruncated marks a saved reply whose frames hit a budget. The
// reply's content still holds the full text.
const soloEventsTruncated = "events_truncated"

// soloEventLog keeps a turn's ACP frames for its saved reply and the live
// snapshot. Consecutive text chunks of one kind fold into one frame, which
// every reader concatenates the same way. Control frames (prompt_begin,
// prompt_done, user_steer, ...) are always kept, so a budget never drops a
// steer or the end of a turn.
type soloEventLog struct {
	frames       []json.RawMessage
	chunk        *soloTextChunk
	textBytes    int
	updates      int
	droppedText  int
	droppedOther int
}

type soloTextChunk struct {
	opID, sessionID, kind string
	text                  strings.Builder
}

// Add keeps one frame as the bridge sent it.
func (l *soloEventLog) Add(raw json.RawMessage) {
	switch class, c := classifySoloFrame(raw); class {
	case soloFrameText:
		if l.textBytes+len(c.text) > soloMaxEventText {
			l.droppedText += len(c.text)
			return
		}
		l.textBytes += len(c.text)
		if l.chunk != nil && l.chunk.opID == c.opID && l.chunk.sessionID == c.sessionID && l.chunk.kind == c.kind {
			l.chunk.text.WriteString(c.text)
			return
		}
		l.flush()
		l.chunk = &soloTextChunk{opID: c.opID, sessionID: c.sessionID, kind: c.kind}
		l.chunk.text.WriteString(c.text)
	case soloFrameUpdate:
		l.flush()
		if l.updates >= soloMaxEventFrames {
			l.droppedOther++
			return
		}
		l.updates++
		l.frames = append(l.frames, append(json.RawMessage(nil), raw...))
	default:
		l.flush()
		l.frames = append(l.frames, append(json.RawMessage(nil), raw...))
	}
}

// Empty reports whether no frame was kept.
func (l *soloEventLog) Empty() bool {
	return len(l.frames) == 0 && l.chunk == nil
}

// Truncated reports what the budgets dropped.
func (l *soloEventLog) Truncated() (textBytes, frames int) {
	return l.droppedText, l.droppedOther
}

// Frames returns a copy of the kept frames, the open text chunk and, when a
// budget dropped anything, a closing events_truncated frame.
func (l *soloEventLog) Frames() []json.RawMessage {
	out := make([]json.RawMessage, 0, len(l.frames)+2)
	for _, f := range l.frames {
		out = append(out, append(json.RawMessage(nil), f...))
	}
	if l.chunk != nil {
		out = append(out, l.chunk.frame())
	}
	if l.droppedText > 0 || l.droppedOther > 0 {
		marker, _ := json.Marshal(map[string]any{"op": "event", "data": map[string]any{
			"type": soloEventsTruncated, "droppedTextBytes": l.droppedText, "droppedFrames": l.droppedOther}})
		out = append(out, marker)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (l *soloEventLog) flush() {
	if l.chunk != nil {
		l.frames = append(l.frames, l.chunk.frame())
		l.chunk = nil
	}
}

func (c *soloTextChunk) frame() json.RawMessage {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{"op": "event", "opId": c.opID, "data": map[string]any{
		"sessionId": c.sessionID, "type": "session_update",
		"update": map[string]any{"sessionUpdate": c.kind, "content": map[string]any{"type": "text", "text": c.text.String()}},
	}})
	return json.RawMessage(bytes.TrimRight(b.Bytes(), "\n"))
}

type soloFrameClass int

const (
	// soloFrameControl: anything but a session update; always kept.
	soloFrameControl soloFrameClass = iota
	// soloFrameUpdate: a session update other than a plain text chunk.
	soloFrameUpdate
	// soloFrameText: a text chunk with nothing beside its text, safe to fold.
	soloFrameText
)

type soloChunkText struct {
	opID, sessionID, kind, text string
}

// classifySoloFrame folds only the exact shape the bridge streams
// ({op,opId,data:{sessionId,type,update:{sessionUpdate,content:{type,text}}}});
// a chunk carrying any other field is kept as sent.
func classifySoloFrame(raw json.RawMessage) (soloFrameClass, soloChunkText) {
	var none soloChunkText
	top, ok := jsonObject(raw)
	if !ok || jsonString(top["op"]) != "event" {
		return soloFrameControl, none
	}
	data, ok := jsonObject(top["data"])
	if !ok || jsonString(data["type"]) != "session_update" {
		return soloFrameControl, none
	}
	update, ok := jsonObject(data["update"])
	if !ok {
		return soloFrameUpdate, none
	}
	kind := jsonString(update["sessionUpdate"])
	if kind != "agent_thought_chunk" && kind != "agent_message_chunk" {
		return soloFrameUpdate, none
	}
	content, ok := jsonObject(update["content"])
	if !ok || !onlyKeys(top, "op", "opId", "data") || !onlyKeys(data, "sessionId", "type", "update") ||
		!onlyKeys(update, "sessionUpdate", "content") || !onlyKeys(content, "type", "text") ||
		jsonString(content["type"]) != "text" {
		return soloFrameUpdate, none
	}
	var opID, sessionID, text string
	if json.Unmarshal(top["opId"], &opID) != nil || json.Unmarshal(data["sessionId"], &sessionID) != nil ||
		json.Unmarshal(content["text"], &text) != nil {
		return soloFrameUpdate, none
	}
	return soloFrameText, soloChunkText{opID: opID, sessionID: sessionID, kind: kind, text: text}
}

func jsonObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, false
	}
	return m, true
}

func jsonString(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

// onlyKeys reports whether m has every key and nothing else.
func onlyKeys(m map[string]json.RawMessage, keys ...string) bool {
	if len(m) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}
