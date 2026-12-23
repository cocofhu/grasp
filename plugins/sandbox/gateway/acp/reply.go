package acp

import (
	"encoding/json"

	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

// Reply folds a turn's frames, as the bridge sent them, into what the turn
// showed. It reads frames the same way the turn itself was aggregated, so a
// caller holding raw frames never parses them again.
type Reply struct {
	r ChatResult
}

// NewReply creates an empty transcript accumulator.
func NewReply() *Reply {
	return &Reply{}
}

// ReplyTool holds a transcript tool call with redacted, truncated text output.
type ReplyTool struct {
	ID, Title string
	Status    messageapi.ToolCallStatus
	Output    string
}

// Add folds one event envelope.
func (p *Reply) Add(raw json.RawMessage) {
	dispatchFrame(raw, &p.r)
}

// Text is the visible reply, across same-turn continuations.
func (p *Reply) Text() string {
	return p.r.VisibleText()
}

// Steers is the input the turn took mid-flight, in order.
func (p *Reply) Steers() []string {
	return append([]string(nil), p.r.Steers...)
}

// SteerItems returns the input and attachment metadata in delivery order.
func (p *Reply) SteerItems() []messageapi.SteerItem {
	return append([]messageapi.SteerItem(nil), p.r.SteerItems...)
}

// Tools lists the tool calls in the order they started.
func (p *Reply) Tools() []ReplyTool {
	out := make([]ReplyTool, len(p.r.ToolCalls))
	for i, tc := range p.r.ToolCalls {
		out[i] = ReplyTool{ID: tc.ID, Title: tc.Title, Status: tc.Status, Output: toolDetail(tc.RawOutput, true)}
	}
	return out
}

// AggregateFrames folds raw event frames into AcpEvents.
func AggregateFrames(frames []json.RawMessage) []messageapi.AcpEvent {
	result := &ChatResult{}
	for _, frame := range frames {
		dispatchFrame(frame, result)
	}
	return result.AcpEvents()
}

// dispatchFrame folds one persisted frame into a display
// aggregate. Usage is ledgered from live turns and ReplayTurn only, never
// from these display reads.
func dispatchFrame(raw json.RawMessage, result *ChatResult) {
	result.apply(decodeFrame(raw), "")
}
