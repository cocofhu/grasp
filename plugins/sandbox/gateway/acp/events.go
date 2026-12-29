package acp

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

const jsonNull = "null"

// Liveness is one {op:"liveness"} heartbeat: what the bridge's no-activity
// watchdog sees while the turn runs.
type Liveness struct {
	// Active reports whether the last sample counted as activity.
	Active bool `json:"active"`
	// CPUMs / IOBytes are the Agent process tree's CPU time and IO since the
	// previous heartbeat.
	CPUMs   int64 `json:"cpuMs"`
	IOBytes int64 `json:"ioBytes"`
	// IdleSec is how long the turn has gone without activity; LimitSec the
	// no-activity limit it is measured against.
	IdleSec  int `json:"idleSec"`
	LimitSec int `json:"limitSec"`
	// LastTool is the title of the most recent tool call.
	LastTool string `json:"lastTool,omitempty"`
}

// ChatResult is the structured aggregation of one prompt turn's
// session_update events from the agent (via the acp-bridge).
//
//   - Narration: concatenated agent_message_chunk text (the visible reply)
//   - Thought:   concatenated agent_thought_chunk text (internal reasoning)
//   - Plan:      latest plan session_update (or extracted from a plan tool)
//   - ToolCalls: aggregated tool calls (merged by toolCallId)
//   - Commands:  latest available_commands_update list
type ChatResult struct {
	// language is the language the record writes the platform's own words in.

	Narration string        `json:"narration,omitempty"`
	Thought   string        `json:"thought,omitempty"`
	Plan      *ACPPlan      `json:"plan,omitempty"`
	ToolCalls []ACPToolCall `json:"tool_calls,omitempty"`
	Commands  []ACPCommand  `json:"commands,omitempty"`

	// Usage is the turn's token accounting from prompt_done.usage (components
	// summed across model buckets). nil = capabilities omitted usage / not
	// reported; non-nil (incl. all zeros) = explicitly reported for this turn.
	Usage        *tokens.TokenUsage `json:"usage,omitempty"`
	UsagePartial bool               `json:"usagePartial,omitempty"`
	// UsageByModel is the per-model breakdown after weak-key merge / optional
	// ACP_BRIDGE_MODEL backfill. Non-nil whenever Usage is non-nil.
	UsageByModel tokens.TokenUsageByModel `json:"usageByModel,omitempty"`

	// Busy carries the latest authoritative queue_state.busy flag from the
	// acp-bridge (true while a session/prompt is in flight). BusySet
	// reports whether a queue_state frame has been observed at all, so callers
	// can distinguish "not yet reported" from an explicit false. Neither is
	// persisted to snapshots; they only drive the live running/idle indicator.
	Busy    bool `json:"-"`
	BusySet bool `json:"-"`

	// ErrorText collects provider/CLI error bodies from {op:event,data.type:
	// "error_text"} frames (quota exhaustion, HTTP 4xx/5xx). Non-empty means
	// the turn failed even when the bridge still emitted prompt_done.
	ErrorText string `json:"errorText,omitempty"`
	// Failed is set when prompt_done.stopReason is "failed" or "refusal".
	Failed bool `json:"-"`
	// SessionReset is set when the bridge answered this turn in a new native
	// CLI session because the previous one could not be resumed.
	SessionReset bool `json:"-"`

	// OpID is the turn id this client sent with {op:chat}; the bridge echoes it
	// on every frame of the turn.
	OpID string `json:"-"`
	// StopReason is prompt_done.stopReason (empty when the turn never finished).
	StopReason ACPStopReason `json:"-"`
	// Interrupted marks a turn that did not finish on its own: the bridge
	// watchdog timed it out, it was cancelled, or this client gave up after its
	// idle window. Narration is partial; ErrorText carries the reason.
	Interrupted bool `json:"-"`
	// Liveness is the latest bridge heartbeat of the turn, if received.
	Liveness *Liveness `json:"-"`

	// Segments are thought/narration sealed at a turn_segment boundary. The
	// fields above stay the segment still being written.
	Segments []ChatSegment `json:"-"`
	// planTools are ids of tool calls folded into Plan, so their later
	// updates (which carry no title) do not surface as anonymous tools.
	planTools map[string]bool
	// Timeline is the open segment's thought / narration / tool steps in the
	// order they arrived (AcpEvents reports it as one kind=timeline event).
	Timeline []ChatStep `json:"-"`
	// Steers is every input the turn took mid-flight, in order. Unlike the
	// Timeline it is never capped or reset at a segment boundary.
	Steers     []string               `json:"-"`
	SteerItems []messageapi.SteerItem `json:"-"`
	// A one-based index keeps the open message addressable past tool rows.
	messageStep int
	messageID   string

	// Prompt / ImageCount / StartedAt / EndedAt describe the request side of
	// the turn. Stamped by the runtime after the turn so the persisted
	// transcript carries the question; never part of AcpEvents() (live
	// streaming must not resend the prompt on every chunk).
	Prompt     string    `json:"-"`
	ImageCount int       `json:"-"`
	StartedAt  time.Time `json:"-"`
	EndedAt    time.Time `json:"-"`
	doneSeen   bool
}

// ChatSegment is one agent row already closed by a same-turn continuation.
type ChatSegment struct {
	Thought   string
	Narration string
}

// sealSegment closes the current thought/narration so the next prompt is a
// new agent row. An empty seal still records the boundary.
func (r *ChatResult) sealSegment() {
	if r == nil {
		return
	}
	r.Segments = append(r.Segments, ChatSegment{Thought: r.Thought, Narration: r.Narration})
	r.Thought = ""
	r.Narration = ""
	r.messageStep = 0
	r.messageID = ""
	// Only the open row has a timeline; steers move on to it so the user's
	// input survives the boundary.
	var steers []ChatStep
	for _, st := range r.Timeline {
		if st.Kind == messageapi.AcpPartSteer {
			steers = append(steers, st)
		}
	}
	r.Timeline = steers
}

// VisibleText is the whole reply the turn showed: the narration of each
// sealed segment, then the open one.
func (r *ChatResult) VisibleText() string {
	if r == nil {
		return ""
	}
	parts := make([]string, 0, len(r.Segments)+1)
	for _, seg := range r.Segments {
		if seg.Narration != "" {
			parts = append(parts, seg.Narration)
		}
	}
	if r.Narration != "" {
		parts = append(parts, r.Narration)
	}
	return strings.Join(parts, "\n\n")
}

// appendErrorText records a provider/bridge error body on the turn. Multiple
// fragments are joined with newlines so a later error_text frame does not
// erase an earlier op:"error" message (or vice versa).
func (r *ChatResult) appendErrorText(s string) {
	if r == nil {
		return
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return
	}
	if r.ErrorText == "" {
		r.ErrorText = s
		return
	}
	r.ErrorText += "\n" + s
}

type ACPPlan struct {
	Entries []ACPPlanEntry `json:"entries"`
}

type ACPPlanEntry struct {
	Content  string        `json:"content"`
	Status   acpPlanStatus `json:"status,omitempty"`
	Priority string        `json:"priority,omitempty"`
}

type ACPToolCall struct {
	ID        string                    `json:"id,omitempty"`
	Title     string                    `json:"title,omitempty"`
	Status    messageapi.ToolCallStatus `json:"status,omitempty"`
	RawInput  json.RawMessage           `json:"raw_input,omitempty"`
	RawOutput json.RawMessage           `json:"raw_output,omitempty"`
	// DurationMs is how long the finished tool ran, when the agent reports it.
	DurationMs int64 `json:"duration_ms,omitempty"`
}

type ACPCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

var planToolNames = map[string]bool{
	"plan":                true,
	"create_plan":         true,
	"cursor_plan":         true,
	"update_todos":        true,
	"cursor_create_plan":  true,
	"cursor_update_todos": true,
}

// normalizeSessionUpdate normalises agent version differences into
// snake_case kind + a flattened map (nested sessionUpdate object lifted up).
func normalizeSessionUpdate(update json.RawMessage) (kind ACPSessionUpdate, flat map[string]any) {
	if len(update) == 0 {
		return acpUpdateUnset, nil
	}
	// Receipt fields may contain integer identifiers beyond float64 precision.
	// Keep their original JSON numbers in both the live and restored reply.
	var raw map[string]any
	decoder := json.NewDecoder(bytes.NewReader(update))
	decoder.UseNumber()
	if err := decoder.Decode(&raw); err != nil {
		return acpUpdateUnset, nil
	}
	flat = mergeNested(raw)
	kind = ACPSessionUpdate(normalizeKindString(extractKindString(flat)))
	return kind, flat
}

func mergeNested(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	su, ok := out["sessionUpdate"]
	if !ok {
		su = out["session_update"]
	}
	if obj, ok := su.(map[string]any); ok {
		for k, v := range obj {
			if _, exists := out[k]; !exists {
				out[k] = v
			}
		}
		delete(out, "sessionUpdate")
		delete(out, "session_update")
	}
	return out
}

func extractKindString(flat map[string]any) string {
	for _, k := range []string{"sessionUpdate", "session_update", "type", "kind"} {
		if v, ok := flat[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func normalizeKindString(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			if i > 0 {
				prev := rune(s[i-1])
				if (prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9') {
					b.WriteByte('_')
				}
			}
			b.WriteRune(r + ('a' - 'A'))
		case r == '-':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isToolKind(k ACPSessionUpdate) bool {
	switch k {
	case acpUpdateToolCall, acpUpdateToolCallUpdate, acpUpdateMCPToolCall, acpUpdateMCPToolCallUpdate:
		return true
	} //exhaustive:ignore Only tool updates belong here.
	return false
}

// AcpEvents flattens an aggregated ChatResult into the ordered AcpEvent
// timeline (thought → plan → tool calls → narration, then the interleaved
// kind=timeline steps of the open row) the session and sandbox UIs render. Single conversion shared by the live turn, the sandbox event-log
// reader, and the interactive console — there is one source of truth for the
// event log: the sandbox itself.
func (r *ChatResult) AcpEvents() []messageapi.AcpEvent {
	if r == nil {
		return nil
	}
	var ev []messageapi.AcpEvent
	t := 0
	for _, seg := range r.Segments {
		if seg.Thought != "" {
			ev = append(ev, messageapi.AcpEvent{T: t, Kind: messageapi.AcpKindThought, Text: seg.Thought})
			t++
		}
		if seg.Narration != "" {
			ev = append(ev, messageapi.AcpEvent{T: t, Kind: messageapi.AcpKindMessage, Text: seg.Narration})
			t++
		}
		ev = append(ev, messageapi.AcpEvent{T: t, Kind: messageapi.AcpKindSegment})
		t++
	}
	if r.Thought != "" {
		// ReAct chat, the timeline, and hard-refresh seed all consume this
		// event: keep the full Thought so UIs never see …(truncated).
		ev = append(ev, messageapi.AcpEvent{T: t, Kind: messageapi.AcpKindThought, Text: r.Thought})
		t++
	}
	if r.Plan != nil && len(r.Plan.Entries) > 0 {
		var lines []string
		for _, e := range r.Plan.Entries {
			lines = append(lines, "- ["+string(e.Status)+"] "+e.Content)
		}
		ev = append(ev, messageapi.AcpEvent{T: t, Kind: messageapi.AcpKindPlan, Text: strings.Join(lines, "\n")})
		t++
	}
	for _, tc := range r.ToolCalls {
		title := tc.Title
		if title == "" {
			title = tc.ID
		}
		ev = append(ev, messageapi.AcpEvent{T: t, Kind: messageapi.AcpKindToolCall, Title: title, Status: tc.Status})
		t++
	}
	if r.Narration != "" {
		// Same as Thought: the visible reply is the full narration, including
		// text longer than the old 8000-byte cap.
		ev = append(ev, messageapi.AcpEvent{T: t, Kind: messageapi.AcpKindMessage, Text: r.Narration})
		t++
	}
	if tl := r.timelineEvent(t); tl != nil {
		ev = append(ev, *tl)
	}
	return ev
}

func dispatchSessionUpdate(kind ACPSessionUpdate, flat map[string]any, result *ChatResult) {
	if result == nil || flat == nil {
		return
	}
	switch {
	case kind == acpUpdateMessage:
		if t := extractContentText(flat["content"]); t != "" {
			result.addMessage(t, stringField(flat, "messageId", "message_id", "itemId", "item_id"))
		}
	case kind == acpUpdateThought:
		if t := extractContentText(flat["content"]); t != "" {
			result.Thought += t
			result.addText(messageapi.AcpPartThought, t)
			result.messageStep = 0
		}
	case kind == acpUpdatePlan:
		if entries := extractPlanEntries(flat); len(entries) > 0 {
			result.Plan = &ACPPlan{Entries: entries}
		}
	case kind == acpUpdateCommands:
		if cmds := extractCommands(flat); len(cmds) > 0 {
			result.Commands = cmds
		}
	case kind == acpUpdateSubagent:
		// The parent journal keeps this observation for child replay. Never
		// advance the parent's text boundary or count a child tool as its own.
		return
	case kind == acpUpdateMode, kind == acpUpdateSessionInfo:
		// silent meta
	case isToolKind(kind):
		applyToolCall(flat, result)
	}
}

func applyToolCall(flat map[string]any, result *ChatResult) {
	id := stringField(flat, "toolCallId", "tool_call_id", "id", "callId")
	title := stringField(flat, "title", "name", "toolName", "tool_name")
	// Providers can supply their own status strings. Preserve the wire value
	// after stringField checks its type, including statuses from older providers.
	status := messageapi.ToolCallStatus(stringField(flat, "status", "state"))
	rawIn := rawField(flat, "rawInput", "raw_input", "input", "arguments", "args")
	rawOut := rawField(flat, "rawOutput", "raw_output", "output", "result", "content")
	duration := msField(flat, "durationMs", "duration_ms")

	normTitle := normalizeKindString(strings.ReplaceAll(title, " ", "_"))
	if planToolNames[normTitle] {
		if entries := extractPlanEntriesFromRaw(rawIn); len(entries) > 0 {
			result.Plan = &ACPPlan{Entries: entries}
		}
		if id != "" {
			if result.planTools == nil {
				result.planTools = map[string]bool{}
			}
			result.planTools[id] = true
		}
		return
	}
	if result.planTools[id] {
		return
	}

	for i := range result.ToolCalls {
		tc := &result.ToolCalls[i]
		if id != "" && tc.ID == id {
			if title != "" {
				tc.Title = title
			}
			if status != messageapi.ToolCallStatusUnset {
				tc.Status = status
			}
			if len(rawIn) > 0 {
				tc.RawInput = rawIn
			}
			if len(rawOut) > 0 {
				tc.RawOutput = rawOut
			}
			if duration > 0 {
				tc.DurationMs = duration
			}
			return
		}
	}
	result.ToolCalls = append(result.ToolCalls, ACPToolCall{
		ID:         id,
		Title:      title,
		Status:     status,
		RawInput:   rawIn,
		RawOutput:  rawOut,
		DurationMs: duration,
	})
	result.addTool(len(result.ToolCalls) - 1)
}

func extractContentText(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	if m, ok := v.(map[string]any); ok {
		if s, ok := m["text"].(string); ok {
			return s
		}
		if inner, ok := m["content"]; ok {
			// ACP tool call content: {type:"content", content:{type:"text", text}}.
			return extractContentText(inner)
		}
		if parts, ok := m["parts"].([]any); ok {
			var b strings.Builder
			for _, p := range parts {
				b.WriteString(extractContentText(p))
			}
			return b.String()
		}
	}
	if arr, ok := v.([]any); ok {
		var b strings.Builder
		for _, p := range arr {
			b.WriteString(extractContentText(p))
		}
		return b.String()
	}
	return ""
}

func extractPlanEntries(flat map[string]any) []ACPPlanEntry {
	raw, ok := flat["entries"]
	if !ok {
		raw = flat["steps"]
	}
	return convertPlanEntries(raw)
}

func extractPlanEntriesFromRaw(rawInput json.RawMessage) []ACPPlanEntry {
	if len(rawInput) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(rawInput, &m); err != nil {
		return nil
	}
	raw, ok := m["entries"]
	if !ok {
		raw = m["todos"]
	}
	if raw == nil {
		raw = m["steps"]
	}
	return convertPlanEntries(raw)
}

func convertPlanEntries(raw any) []ACPPlanEntry {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]ACPPlanEntry, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		entry := ACPPlanEntry{
			Content:  stringField(m, "content", "title", "text", "description"),
			Status:   normalizeStatus(stringField(m, "status", "state")),
			Priority: stringField(m, "priority"),
		}
		if entry.Content == "" {
			continue
		}
		out = append(out, entry)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeStatus(s string) acpPlanStatus {
	status := acpPlanStatus(strings.ToLower(strings.TrimSpace(s)))
	switch status {
	case acpPlanPending, acpPlanInProgress, acpPlanCompleted, acpPlanCancelled:
		return status
	case acpPlanUnset:
		return acpPlanPending
	}
	return acpPlanPending
}

func extractCommands(flat map[string]any) []ACPCommand {
	raw, ok := flat["availableCommands"]
	if !ok {
		raw = flat["commands"]
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]ACPCommand, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		c := ACPCommand{
			Name:        stringField(m, "name", "command"),
			Description: stringField(m, "description", "summary"),
		}
		if c.Name == "" {
			continue
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func stringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

// msField reads a non-negative millisecond count (JSON number or numeric string).
func msField(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		var n float64
		switch v := m[k].(type) {
		case float64:
			n = v
		case json.Number:
			f, err := v.Float64()
			if err != nil {
				continue
			}
			n = f
		case string:
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				continue
			}
			n = f
		default:
			continue
		}
		if n > 0 && n < math.MaxInt64 {
			return int64(n)
		}
	}
	return 0
}

func rawField(m map[string]any, keys ...string) json.RawMessage {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		buf, err := json.Marshal(v)
		if err != nil || len(buf) == 0 || string(buf) == jsonNull {
			continue
		}
		return json.RawMessage(buf)
	}
	return nil
}
