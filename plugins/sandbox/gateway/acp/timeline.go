package acp

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/cocofhu/grasp/kernel/i18n"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/identity/audit/api/redact"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

const mediaDataKey = "data"

// ChatStep is one entry of the open row's timeline: a run of thought or
// narration text, or a pointer into ToolCalls.
type ChatStep struct {
	Kind      messageapi.AcpPartKind
	Text      string
	CreatedAt string
	ImageURLs []string
	Tool      int
}

const (
	// MaxTimelineSteps caps the steps one row reports. A longer row drops
	// earlier process steps so the recent ones fit. The last non-empty
	// message is always kept, in full, with no ellipsis.
	MaxTimelineSteps = 120
	// maxTimelineText budgets tool details. Prose is counted so later tool
	// input/output can be dropped, but thought and message text are not cut.
	maxTimelineText = 64 << 10
	maxToolSummary  = 160
	maxToolDetail   = 2000
)

// addText appends a thought/message chunk, extending the last step when it is
// of the same kind.
func (r *ChatResult) addText(kind messageapi.AcpPartKind, text string) {
	if n := len(r.Timeline); n > 0 && r.Timeline[n-1].Kind == kind {
		r.Timeline[n-1].Text += text
		return
	}
	r.Timeline = append(r.Timeline, ChatStep{Kind: kind, Text: text})
}

// Tool progress is independent of message boundaries. Older providers without
// IDs stream one message until a thought, steer or segment ends it. Keep the
// same rule in acpReply.ts so history and live output match the saved text.
func (r *ChatResult) addMessage(text, id string) {
	if r.messageStep == 0 || r.messageID != id {
		if r.Narration != "" {
			r.Narration = strings.TrimRight(r.Narration, "\n") + "\n\n"
		}
		r.Timeline = append(r.Timeline, ChatStep{Kind: messageapi.AcpPartMessage})
		r.messageStep = len(r.Timeline)
		r.messageID = id
	}
	r.Narration += text
	r.Timeline[r.messageStep-1].Text += text
}

// addSteer records input the running turn took mid-flight, from its
// user_steer event. Steers never merge: each one is a separate user message.
func (r *ChatResult) addSteer(data json.RawMessage) {
	if r == nil {
		return
	}
	var ev struct {
		Text        string             `json:"text"`
		CreatedAt   string             `json:"createdAt"`
		FileNames   []string           `json:"fileNames"`
		ImageURLs   []string           `json:"imageURLs"`
		Attachments []blob.PromptImage `json:"steerAttachments"`
	}
	if json.Unmarshal(data, &ev) != nil {
		return
	}
	if text := messageapi.SteerText(i18n.EN, ev.Text, ev.FileNames, len(ev.ImageURLs)); text != "" {
		r.Timeline = append(r.Timeline, ChatStep{Kind: messageapi.AcpPartSteer, Text: text, CreatedAt: ev.CreatedAt, ImageURLs: append([]string(nil), ev.ImageURLs...)})
		r.Steers = append(r.Steers, text)
		r.SteerItems = append(r.SteerItems, messageapi.SteerItem{Text: ev.Text, Attachments: steerImageMetadata(ev.Attachments)})
		r.messageStep = 0
	}
}

func (r *ChatResult) addTool(idx int) {
	r.Timeline = append(r.Timeline, ChatStep{Kind: messageapi.AcpPartTool, Tool: idx})
}

// timelineStepIndexes picks which timeline entries to report. At most
// MaxTimelineSteps. When the row is longer, earlier process steps are
// dropped. The last non-empty message of the whole timeline is always kept.
func (r *ChatResult) timelineStepIndexes() []int {
	lastMsg := -1
	eligible := make([]int, 0, len(r.Timeline))
	for i, st := range r.Timeline {
		if st.Kind == messageapi.AcpPartTool {
			if st.Tool < 0 || st.Tool >= len(r.ToolCalls) {
				continue
			}
		} else if strings.TrimSpace(st.Text) == "" {
			continue
		} else if st.Kind == messageapi.AcpPartMessage {
			lastMsg = i
		}
		eligible = append(eligible, i)
	}
	if len(eligible) <= MaxTimelineSteps {
		return eligible
	}
	kept := append([]int(nil), eligible[len(eligible)-MaxTimelineSteps:]...)
	if lastMsg >= 0 && lastMsg < kept[0] {
		kept = append([]int{lastMsg}, kept[1:]...)
	}
	return kept
}

// timelineEvent renders the open row's steps (nil when there are none).
func (r *ChatResult) timelineEvent(t int) *messageapi.AcpEvent {
	if len(r.Timeline) == 0 {
		return nil
	}
	indexes := r.timelineStepIndexes()
	if len(indexes) == 0 {
		return nil
	}
	parts := make([]messageapi.AcpPart, 0, len(indexes))
	budget := maxTimelineText
	for _, i := range indexes {
		st := r.Timeline[i]
		if st.Kind == messageapi.AcpPartTool {
			p := toolPart(r.ToolCalls[st.Tool])
			budget -= len(p.Summary) + len(p.Input) + len(p.Output)
			if budget < 0 {
				p.Input, p.Output = "", ""
			}
			parts = append(parts, p)
			continue
		}
		// Chat prose is the text the ReAct bubble shows. Deliver the accumulated
		// original even when it exceeds the old 8000-byte step cap or the
		// remaining 64KiB budget. Counting it still lets later tool details drop.
		text := st.Text
		budget -= len(text)
		parts = append(parts, messageapi.AcpPart{Kind: st.Kind, Text: text, CreatedAt: st.CreatedAt, ImageURLs: append([]string(nil), st.ImageURLs...)})
	}
	if len(parts) == 0 {
		return nil
	}
	return &messageapi.AcpEvent{T: t, Kind: messageapi.AcpKindTimeline, Parts: parts}
}

func toolPart(tc ACPToolCall) messageapi.AcpPart {
	title := tc.Title
	if title == "" {
		title = tc.ID
	}
	return messageapi.AcpPart{
		Kind:    messageapi.AcpPartTool,
		Title:   title,
		Status:  tc.Status,
		Summary: ToolSummary(tc.RawInput),
		Input:   toolDetail(tc.RawInput, false),
		Output:  toolDetail(tc.RawOutput, true),

		DurationMs: tc.DurationMs,
	}
}

// summaryKeys are the argument names that best describe a call, in order.
var summaryKeys = []string{
	"command", "cmd", "file_path", "filePath", "path", "target_file", "targetFile",
	"url", "uri", "pattern", "glob_pattern", "query", "search_term", "name", "description",
}

// ToolSummary is a redacted one-line description of a tool call's input (the
// command, path, URL or query it ran on), or "" when none is recognisable.
func ToolSummary(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	for _, k := range summaryKeys {
		if s := summaryValue(m[k]); strings.TrimSpace(s) != "" {
			return oneLine(s, maxToolSummary)
		}
	}
	return ""
}

func summaryValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		var parts []string
		for _, x := range t {
			if s, ok := x.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}

func oneLine(s string, maxRunes int) string {
	s = redact.RedactSecrets(strings.Join(strings.Fields(s), " "))
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return string(r[:maxRunes-1]) + "…"
}

// toolDetail renders a tool input (pretty JSON) or output (its text content
// when it has one), redacted and truncated for the chat.
func toolDetail(raw json.RawMessage, output bool) string {
	if len(raw) == 0 {
		return ""
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	var s string
	if output {
		s = outputText(v)
	}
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
