package acp

import (
	"encoding/json"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

// Reply folds a turn's frames, as the bridge sent them, into what the turn
// showed. It reads frames the same way the turn itself was aggregated, so a
// caller holding raw frames never parses them again.
type Reply struct {
	r ChatResult
}

// NewReply folds frames writing the platform's own words (such as a steer's
// attachment line) in language l; the zero Reply writes Chinese.
func NewReply(l lang.Tag) *Reply {
	return &Reply{r: ChatResult{language: l}}
}

// ReplyTool holds a transcript tool call with redacted, truncated text output.
type ReplyTool struct {
	ID, Title string
	Status    models.ToolCallStatus
	Output    string
}

// Add folds one frame, wrapped or bare.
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
func (p *Reply) SteerItems() []models.SteerItem {
	return append([]models.SteerItem(nil), p.r.SteerItems...)
}

// Tools lists the tool calls in the order they started.
func (p *Reply) Tools() []ReplyTool {
	out := make([]ReplyTool, len(p.r.ToolCalls))
	for i, tc := range p.r.ToolCalls {
		out[i] = ReplyTool{ID: tc.ID, Title: tc.Title, Status: tc.Status, Output: toolDetail(tc.RawOutput, true)}
	}
	return out
}
