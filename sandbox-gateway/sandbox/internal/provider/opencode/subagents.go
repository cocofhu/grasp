package opencode

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"backend/internal/provider"
)

// childSession only lives for the turn that saw its session.created. The
// server's SSE stream also contains unrelated sessions, previous prompts,
// and several assistant messages per child (one per model step).
type childSession struct {
	name, status, assistantID, runID, parentID string
	created                                    int64
	reply                                      childReply
}

// A text part is a growing snapshot, not a delta. Keep first-seen part
// order and only publish once the assistant has finished, so replayed
// snapshots cannot shorten a reply or split a secret across updates.
type childReply struct {
	index    map[string]int
	parts    []string
	size     int
	overflow bool
}

// Leave room for redaction before the shared public field limit is applied.
// Discard oversized snapshots instead of cutting through a private value.
const (
	maxChildReplyParts = 128
	maxChildReplyBytes = 64 << 10
)

func (r *childReply) observe(id, text string) {
	if id == "" || r.overflow {
		return
	}
	if r.index == nil {
		r.index = make(map[string]int)
	}
	i, found := r.index[id]
	if !found {
		if len(r.parts) >= maxChildReplyParts || len(id) > 256 {
			*r = childReply{overflow: true}
			return
		}
		i = len(r.parts)
		r.index[id] = i
		r.parts = append(r.parts, "")
	}
	previous := r.parts[i]
	if len(text) <= len(previous) || !strings.HasPrefix(text, previous) {
		return
	}
	r.size += len(text) - len(previous)
	if r.size > maxChildReplyBytes {
		*r = childReply{overflow: true}
		return
	}
	r.parts[i] = text
}

func (s *session) childCreated(id, title string, created int64) {
	s.childMu.Lock()
	defer s.childMu.Unlock()
	s.mu.Lock()
	t := s.turn
	if t == nil || id == "" || id == s.id || s.seenChildren[id] || created > 0 && created < t.since {
		s.mu.Unlock()
		return
	}
	if t.children == nil {
		t.children = make(map[string]*childSession)
	}
	t.children[id] = &childSession{name: title, status: "running", created: created}
	s.seenChildren[id] = true
	s.unstarted[id] = time.Now()
	s.mu.Unlock()
	s.emitChild(provider.SubagentEvent{ID: id, Name: title, Status: "running"})
}

// childEvent deliberately has no fallback to the parent transcript. Avoid
// holding the session lock while delivering events to a caller's callback.
func (s *session) childEvent(id string, apply func(*childSession) provider.SubagentEvent) {
	s.childMu.Lock()
	defer s.childMu.Unlock()
	s.mu.Lock()
	if s.turn == nil || s.turn.children[id] == nil {
		s.mu.Unlock()
		return
	}
	child := s.turn.children[id]
	ev := apply(child)
	if ev.Status == "" && ev.Result == "" && ev.ToolID == "" {
		s.mu.Unlock()
		return
	}
	ev.ID = id
	ev.RunID = child.runID
	if child.runID != "" {
		ev.Name = child.name
	}
	s.mu.Unlock()
	s.emitChild(ev)
}

func (s *session) emitChild(ev provider.SubagentEvent) {
	if update := provider.SubagentUpdate(ev, s.env...); update != nil {
		s.emitUpdate(update)
	}
}

func (c *childSession) active() bool {
	return c.status == "running" || c.status == "unknown"
}

func (c *childSession) change(status string) provider.SubagentEvent {
	if !c.active() || c.status == status {
		return provider.SubagentEvent{}
	}
	c.status = status
	return provider.SubagentEvent{Status: status}
}

// An idle or deleted session has ended activity. Only a successful final
// assistant message confirms a completed task.
func (s *session) childStatus(id, status string) {
	s.started(id)
	s.childEvent(id, func(c *childSession) provider.SubagentEvent {
		switch status {
		case "idle", "deleted":
			return c.change("unknown")
		case "busy", "retry":
			// After idle, only an assistant message identifies the prompt
			// that resumed. Keep the previous run unknown until then.
			if c.status == "unknown" && c.parentID != "" {
				return provider.SubagentEvent{}
			}
			return c.change("running")
		default:
			return provider.SubagentEvent{}
		}
	})
}

func (c *childSession) failed(e *errorInfo) provider.SubagentEvent {
	if e.Name == abortedError {
		return c.change("cancelled")
	}
	return c.change("failed")
}

func (c *childSession) message(m messageInfo) provider.SubagentEvent {
	if m.Role != "assistant" || m.ID == "" || m.Time.Created > 0 && m.Time.Created < c.created {
		return provider.SubagentEvent{}
	}
	newParent := m.ParentID != "" && c.parentID != "" && m.ParentID != c.parentID
	if !c.active() || c.status == "unknown" && newParent {
		// A new prompt can reuse an idle child. Require a fresh turn and
		// timestamp rather than trusting a delayed busy or message replay.
		if m.ParentID == "" || m.ParentID == c.parentID || m.ID == c.assistantID || m.Time.Created <= c.created {
			return provider.SubagentEvent{}
		}
		c.runID = m.ParentID
		c.status = "unknown"
	}
	final := m.Finish == "stop" && m.Time.Completed != 0
	if c.status == "unknown" && c.assistantID == m.ID && m.Error == nil && !final {
		// Replaying the last model step after idle does not resume the run.
		return provider.SubagentEvent{}
	}
	if c.assistantID != m.ID {
		c.reply = childReply{}
		c.assistantID = m.ID
	}
	if m.ParentID != "" {
		c.parentID = m.ParentID
	}
	c.created = max(c.created, m.Time.Created)
	if m.Error != nil {
		return c.failed(m.Error)
	}
	if final {
		ev := c.change("completed")
		ev.Result = strings.Join(c.reply.parts, "")
		c.reply = childReply{}
		return ev
	}
	return c.change("running")
}

// Child results use full snapshots. Deltas can split a secret and also
// occur in reasoning parts. Never copy a child tool's input, console output
// or error body. A numeric exit status is safe to show.
func (c *childSession) part(p part) provider.SubagentEvent {
	if !c.active() || p.MessageID == "" || p.MessageID != c.assistantID || p.Synthetic || p.Ignored {
		return provider.SubagentEvent{}
	}
	if p.Type == "text" {
		c.reply.observe(p.ID, p.Text)
		return provider.SubagentEvent{}
	}
	if p.Type != "tool" || p.State == nil || p.Tool == "" || p.CallID == "" {
		return provider.SubagentEvent{}
	}
	ev := provider.SubagentEvent{ToolID: p.CallID, ToolTitle: p.Tool}
	switch p.State.Status {
	case "running", "completed":
		ev.ToolStatus = p.State.Status
	case "error":
		ev.ToolStatus = "failed"
	default:
		return provider.SubagentEvent{}
	}
	var metadata struct {
		Exit *int `json:"exit"`
	}
	if json.Unmarshal(p.State.Metadata, &metadata) == nil && metadata.Exit != nil {
		ev.ToolOutput = "exit=" + strconv.Itoa(*metadata.Exit)
	}
	return ev
}
