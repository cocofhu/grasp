package acp

import (
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/identity/audit/api/redact"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

const mediaDataKey = "data"

const maxToolDetail = 2000

// Tool progress is independent of message boundaries. Older providers without
// IDs stream one message until a thought, steer or segment ends it. Keep the
// same rule in acpReply.ts so history and live output match the saved text.
func (r *ChatResult) addMessage(text, id string) {
	if !r.messageOpen || r.messageID != id {
		if r.Narration != "" {
			r.Narration = strings.TrimRight(r.Narration, "\n") + "\n\n"
		}
		r.messageOpen = true
		r.messageID = id
	}
	r.Narration += text
}

// addSteer records input the running turn took mid-flight, from its
// user_steer event. Steers never merge: each one is a separate user message.
func (r *ChatResult) addSteer(data json.RawMessage) {
	if r == nil {
		return
	}
	var ev struct {
		Text        string             `json:"text"`
		FileNames   []string           `json:"fileNames"`
		ImageURLs   []string           `json:"imageURLs"`
		Attachments []blob.PromptImage `json:"steerAttachments"`
	}
	if json.Unmarshal(data, &ev) != nil {
		return
	}
	if text := messageapi.SteerText(i18n.EN, ev.Text, ev.FileNames, len(ev.ImageURLs)); text != "" {
		r.Steers = append(r.Steers, text)
		r.SteerItems = append(r.SteerItems, messageapi.SteerItem{Text: ev.Text, Attachments: steerImageMetadata(ev.Attachments)})
		r.messageOpen = false
	}
}

// toolDetail returns a redacted and bounded text representation of tool output.
func toolDetail(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	s := outputText(v)
	if s == "" {
		buf, err := json.MarshalIndent(maskKeys(v, 0), "", "  ")
		if err != nil {
			return ""
		}
		s = string(buf)
	}
	s = strings.TrimSpace(redact.RedactSecrets(s))
	if s == "" || s == "{}" || s == "[]" || s == jsonNull || s == `""` {
		return ""
	}
	return redact.TruncateBytes(s, maxToolDetail, "\n…(truncated)")
}

// outputText pulls readable text out of common tool result shapes
// ({stdout,stderr}, {output}, {content:[{text}]}, plain strings).
func outputText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		return extractContentText(t)
	case map[string]any:
		if s, ok := t["stdout"].(string); ok && strings.TrimSpace(s) != "" {
			if e, ok := t["stderr"].(string); ok && strings.TrimSpace(e) != "" {
				return s + "\n" + e
			}
			return s
		}
		for _, k := range []string{"output", "text", "result", "stderr"} {
			if s, ok := t[k].(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
		if c, ok := t["content"]; ok {
			return extractContentText(c)
		}
	}
	return ""
}

var secretKeyHints = []string{"password", "passwd", "secret", "token", "apikey", "api_key", "access_key", "private_key", "credential", "authorization", "cookie"}

func secretKey(k string) bool {
	lk := strings.ToLower(strings.ReplaceAll(k, "-", "_"))
	for _, h := range secretKeyHints {
		if strings.Contains(lk, h) {
			return true
		}
	}
	return false
}

// maskKeys hides secret-named values and inline media bytes.
func maskKeys(v any, depth int) any {
	if depth > 8 {
		return "…"
	}
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		media := t["type"] == "image" || t["type"] == "audio"
		for k, x := range t {
			if media && k == mediaDataKey {
				out[k] = "…"
			} else if secretKey(k) {
				out[k] = redact.SecretMask
			} else {
				out[k] = maskKeys(x, depth+1)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = maskKeys(x, depth+1)
		}
		return out
	}
	return v
}
