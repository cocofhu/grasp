// Package acpchunk folds the text chunks an ACP bridge streams. A long turn
// streams tens of thousands of few-token thought and reply chunks; consecutive
// chunks of one run join into one frame that every reader concatenates the
// same way.
package acpchunk

import (
	"bytes"
	"encoding/json"
)

// Split reports the run a frame continues and its text. Only the exact shape
// the bridge streams folds
// ({op,opId,data:{sessionId,type,update:{sessionUpdate,content:{type,text}}}});
// messageId, when present on reply text, is part of the run identity.
func Split(raw json.RawMessage) (run, text string, ok bool) {
	top, _ := object(raw)
	return split(top)
}

func split(top map[string]json.RawMessage) (run, text string, ok bool) {
	if frameOp(str(top["op"])) != frameOpEvent || !onlyKeys(top, "op", "opId", "data") {
		return "", "", false
	}
	data, ok := object(top["data"])
	if !ok || frameType(str(data["type"])) != frameTypeSessionUpdate || !onlyKeys(data, "sessionId", "type", "update") {
		return "", "", false
	}
	update, ok := object(data["update"])
	messageID := str(update["messageId"])
	identified := messageID != "" && chunkKind(str(update["sessionUpdate"])) == chunkMessage && onlyKeys(update, "sessionUpdate", "content", "messageId")
	if !ok || !identified && !onlyKeys(update, "sessionUpdate", "content") {
		return "", "", false
	}
	kind := chunkKind(str(update["sessionUpdate"]))
	if kind != chunkThought && kind != chunkMessage {
		return "", "", false
	}
	content, ok := object(update["content"])
	if !ok || !onlyKeys(content, "type", "text") || contentType(str(content["type"])) != contentText {
		return "", "", false
	}
	var opID, sessionID string
	if json.Unmarshal(top["opId"], &opID) != nil || json.Unmarshal(data["sessionId"], &sessionID) != nil ||
		json.Unmarshal(content["text"], &text) != nil {
		return "", "", false
	}
	parts := []string{opID, sessionID, string(kind)}
	if identified {
		parts = append(parts, messageID)
	}
	key, _ := json.Marshal(parts)
	return string(key), text, true
}

// Join renders text as one chunk frame of run, as Split read it.
func Join(run, text string) json.RawMessage {
	var key [4]string
	_ = json.Unmarshal([]byte(run), &key)
	update := map[string]any{"sessionUpdate": key[2], "content": map[string]any{"type": string(contentText), "text": text}}
	if key[3] != "" {
		update["messageId"] = key[3]
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{"op": string(frameOpEvent), "opId": key[0], "data": map[string]any{
		"sessionId": key[1], "type": string(frameTypeSessionUpdate),
		"update": update,
	}})
	return json.RawMessage(bytes.TrimRight(b.Bytes(), "\n"))
}

// Folder is Split and Join as a value, for a chat stream's replay buffer.
type Folder struct{}

func (Folder) Split(raw json.RawMessage) (string, string, bool) { return Split(raw) }
func (Folder) Join(run, text string) json.RawMessage            { return Join(run, text) }

func object(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, false
	}
	return m, true
}

func str(raw json.RawMessage) string {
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
