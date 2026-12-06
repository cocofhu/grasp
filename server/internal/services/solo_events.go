package services

import (
	"bytes"
	"encoding/json"
	"strings"
)

// soloEventLog keeps every ACP frame of a turn for its saved reply and the
// live snapshot. A long turn streams tens of thousands of few-token chunks, so
// consecutive text chunks of one kind fold into one frame, which every reader
// concatenates the same way. Every other frame is kept as sent.
type soloEventLog struct {
	frames []json.RawMessage
	chunk  *soloTextChunk
}

type soloTextChunk struct {
	opID, sessionID, kind string
	text                  strings.Builder
}

// Add keeps one frame as the bridge sent it.
func (l *soloEventLog) Add(raw json.RawMessage) {
	c, ok := soloTextChunkOf(raw)
	if !ok {
		l.flush()
		l.frames = append(l.frames, append(json.RawMessage(nil), raw...))
		return
	}
	if l.chunk != nil && l.chunk.opID == c.opID && l.chunk.sessionID == c.sessionID && l.chunk.kind == c.kind {
		l.chunk.text.WriteString(c.text)
		return
	}
	l.flush()
	l.chunk = &soloTextChunk{opID: c.opID, sessionID: c.sessionID, kind: c.kind}
	l.chunk.text.WriteString(c.text)
}

// Empty reports whether no frame was kept.
func (l *soloEventLog) Empty() bool {
	return len(l.frames) == 0 && l.chunk == nil
}

// Frames returns a copy of the kept frames, including the open text chunk.
func (l *soloEventLog) Frames() []json.RawMessage {
	if l.Empty() {
		return nil
	}
	out := make([]json.RawMessage, 0, len(l.frames)+1)
	for _, f := range l.frames {
		out = append(out, append(json.RawMessage(nil), f...))
	}
	if l.chunk != nil {
		out = append(out, l.chunk.frame())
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

type soloChunkText struct {
	opID, sessionID, kind, text string
}

// soloTextChunkOf folds only the exact shape the bridge streams
// ({op,opId,data:{sessionId,type,update:{sessionUpdate,content:{type,text}}}});
// a chunk carrying any other field is kept as sent.
func soloTextChunkOf(raw json.RawMessage) (soloChunkText, bool) {
	var none soloChunkText
	top, ok := jsonObject(raw)
	if !ok || jsonString(top["op"]) != "event" || !onlyKeys(top, "op", "opId", "data") {
		return none, false
	}
	data, ok := jsonObject(top["data"])
	if !ok || jsonString(data["type"]) != "session_update" || !onlyKeys(data, "sessionId", "type", "update") {
		return none, false
	}
	update, ok := jsonObject(data["update"])
	if !ok || !onlyKeys(update, "sessionUpdate", "content") {
		return none, false
	}
	kind := jsonString(update["sessionUpdate"])
	if kind != "agent_thought_chunk" && kind != "agent_message_chunk" {
		return none, false
	}
	content, ok := jsonObject(update["content"])
	if !ok || !onlyKeys(content, "type", "text") || jsonString(content["type"]) != "text" {
		return none, false
	}
	var opID, sessionID, text string
	if json.Unmarshal(top["opId"], &opID) != nil || json.Unmarshal(data["sessionId"], &sessionID) != nil ||
		json.Unmarshal(content["text"], &text) != nil {
		return none, false
	}
	return soloChunkText{opID: opID, sessionID: sessionID, kind: kind, text: text}, true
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
