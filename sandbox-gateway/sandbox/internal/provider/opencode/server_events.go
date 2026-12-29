package opencode

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"backend/internal/provider"
)

const abortedError = "MessageAbortedError"

type event struct {
	Type       string          `json:"type"`
	Properties json.RawMessage `json:"properties"`
}

type errorInfo struct {
	Name string `json:"name"`
	Data struct {
		Message string `json:"message"`
	} `json:"data"`
}

func (e *errorInfo) text() string {
	if e == nil {
		return ""
	}
	if e.Data.Message != "" {
		return e.Data.Message
	}
	return e.Name
}

type messageInfo struct {
	Summary   json.RawMessage `json:"summary"` // object on user messages, boolean on assistant messages
	Tokens    *tokens         `json:"tokens"`
	SessionID string          `json:"sessionID"`
	Finish    string          `json:"finish"`
	ID        string          `json:"id"`
	Role      string          `json:"role"`
	ParentID  string          `json:"parentID"`
	Error     *errorInfo      `json:"error"`
	Time      struct {
		Created   int64 `json:"created"`
		Completed int64 `json:"completed"`
	} `json:"time"`
}

type tokens struct {
	Input     *int64 `json:"input"`
	Output    *int64 `json:"output"`
	Reasoning int64  `json:"reasoning"`
	Cache     struct {
		Read  int64 `json:"read"`
		Write int64 `json:"write"`
	} `json:"cache"`
}

type toolState struct {
	Metadata json.RawMessage `json:"metadata"`
	Status   string          `json:"status"`
	Input    json.RawMessage `json:"input"`
	Output   any             `json:"output"`
	Error    any             `json:"error"`
}

type part struct {
	SessionID string     `json:"sessionID"`
	Synthetic bool       `json:"synthetic"`
	Ignored   bool       `json:"ignored"`
	ID        string     `json:"id"`
	MessageID string     `json:"messageID"`
	Type      string     `json:"type"`
	Text      string     `json:"text"`
	Tool      string     `json:"tool"`
	CallID    string     `json:"callID"`
	State     *toolState `json:"state"`
	Tokens    *tokens    `json:"tokens"`
}

type partKey struct {
	messageID string
	partID    string
}

// partState is what was already forwarded for one part.
type partState struct {
	kind    string // agent_message_chunk / agent_thought_chunk
	emitted string
	started bool // tool parts: the tool_call was emitted
}

// settledPart marks an ended turn's parts and any step whose usage has
// already been recorded. A replay carries the same message and part IDs.
var settledPart = &partState{}

// onEvent routes the shared event stream. Only this session's messages
// affect its transcript, usage and turn completion. Child sessions are
// observed separately and only after their parent was verified.
func (s *session) onEvent(raw json.RawMessage) {
	var ev event
	if err := json.Unmarshal(raw, &ev); err != nil {
		log.Printf("opencode: cannot parse an event: %v", err)
		return
	}
	switch ev.Type {
	case "message.updated", "message.part.updated", "message.part.delta":
		s.onMessageEvent(ev)
	case "session.updated":
		var p struct {
			Info struct {
				ID    string `json:"id"`
				Title string `json:"title"`
			} `json:"info"`
		}
		if json.Unmarshal(ev.Properties, &p) != nil || p.Info.ID == "" || p.Info.Title == "" || p.Info.Title == "Grasp" {
			return
		}
		s.mu.Lock()
		active := p.Info.ID == s.id && s.turn != nil
		if p.Info.ID == s.id && !active {
			s.pendingTitles.Add(p.Info.Title)
		}
		s.mu.Unlock()
		if active {
			s.emitUpdate(provider.TitleUpdate(p.Info.Title))
		}
	case "session.created":
		var p struct {
			Info struct {
				ID       string `json:"id"`
				ParentID string `json:"parentID"`
				Title    string `json:"title"`
				Time     struct {
					Created int64 `json:"created"`
				} `json:"time"`
			} `json:"info"`
		}
		if json.Unmarshal(ev.Properties, &p) == nil && p.Info.ParentID != "" && p.Info.ParentID == s.id {
			s.childCreated(p.Info.ID, p.Info.Title, p.Info.Time.Created)
		}
	case "session.deleted":
		var p struct {
			Info struct {
				ID string `json:"id"`
			} `json:"info"`
		}
		if json.Unmarshal(ev.Properties, &p) == nil {
			s.childStatus(p.Info.ID, "deleted")
		}
	case "session.status":
		var p struct {
			SessionID string `json:"sessionID"`
			Status    struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"status"`
		}
		if json.Unmarshal(ev.Properties, &p) != nil {
			return
		}
		if p.SessionID != s.id {
			s.childStatus(p.SessionID, p.Status.Type)
			return
		}
		switch p.Status.Type {
		case "busy":
			s.mu.Lock()
			if t := s.turn; t != nil {
				t.busy = true
			}
			s.mu.Unlock()
		case "retry":
			log.Printf("opencode: retrying the model request: %s", p.Status.Message)
		case "idle":
			s.idle()
		}
	case "session.compacted":
		var p struct {
			SessionID string `json:"sessionID"`
		}
		if json.Unmarshal(ev.Properties, &p) == nil && p.SessionID == s.id {
			s.mu.Lock()
			if r := s.compact; r != nil {
				r.observed = true
			}
			s.mu.Unlock()
		}
	case "session.idle":
		var p struct {
			SessionID string `json:"sessionID"`
		}
		if json.Unmarshal(ev.Properties, &p) != nil {
			return
		}
		if p.SessionID == s.id {
			s.idle()
		} else {
			s.childStatus(p.SessionID, "idle")
		}
	case "session.error":
		var p struct {
			SessionID string     `json:"sessionID"`
			Error     *errorInfo `json:"error"`
		}
		if json.Unmarshal(ev.Properties, &p) != nil || p.Error == nil {
			return
		}
		if p.SessionID == s.id || p.SessionID == "" {
			if p.SessionID == s.id && p.Error != nil {
				s.mu.Lock()
				if r := s.compact; r != nil {
					r.state = provider.CompactFailed
					if p.Error.Name == abortedError {
						r.state = provider.CompactCancelled
					}
				}
				s.mu.Unlock()
			}
			s.turnError(p.Error)
		} else {
			s.childEvent(p.SessionID, func(c *childSession) provider.SubagentEvent { return c.failed(p.Error) })
		}
	case "permission.asked":
		s.answer(ev.Properties, "/permission/%s/reply", map[string]any{"reply": "always"})
	case "question.asked":
		s.answer(ev.Properties, "/question/%s/reject", nil)
	}
}

// Some servers send the session ID only on the nested info or part.
// If both IDs are present they must agree.
func (s *session) onMessageEvent(ev event) {
	switch ev.Type {
	case "message.updated":
		var p struct {
			SessionID string      `json:"sessionID"`
			Info      messageInfo `json:"info"`
		}
		if json.Unmarshal(ev.Properties, &p) != nil {
			return
		}
		if p.SessionID == "" {
			p.SessionID = p.Info.SessionID
		}
		if p.SessionID == "" || p.Info.SessionID != "" && p.Info.SessionID != p.SessionID {
			return
		}
		if p.SessionID == s.id {
			s.messageUpdated(p.Info)
		} else {
			s.childEvent(p.SessionID, func(c *childSession) provider.SubagentEvent { return c.message(p.Info) })
		}
	case "message.part.updated":
		var p struct {
			SessionID string `json:"sessionID"`
			Part      part   `json:"part"`
		}
		if json.Unmarshal(ev.Properties, &p) != nil {
			return
		}
		if p.SessionID == "" {
			p.SessionID = p.Part.SessionID
		}
		if p.SessionID == "" || p.Part.SessionID != "" && p.Part.SessionID != p.SessionID {
			return
		}
		if p.SessionID == s.id {
			s.partUpdated(p.Part)
		} else {
			s.childEvent(p.SessionID, func(c *childSession) provider.SubagentEvent { return c.part(p.Part) })
		}
	case "message.part.delta":
		var p struct {
			SessionID string `json:"sessionID"`
			MessageID string `json:"messageID"`
			PartID    string `json:"partID"`
			Field     string `json:"field"`
			Delta     string `json:"delta"`
		}
		if json.Unmarshal(ev.Properties, &p) == nil && p.SessionID == s.id && p.Field == "text" {
			s.partDelta(p.MessageID, p.PartID, p.Delta)
		}
	}
}

// started forgets a child session once it reports a status of its own.
func (s *session) started(id string) {
	s.mu.Lock()
	delete(s.unstarted, id)
	s.mu.Unlock()
}

func (s *session) messageUpdated(info messageInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roles[info.ID] = info.Role
	if r := s.compact; r != nil && info.Role == "assistant" && string(info.Summary) == "true" && !r.old[info.ID] {
		r.measure(info)
		if info.Error != nil {
			r.state = provider.CompactFailed
		}
	}
	t := s.turn
	if t == nil {
		return
	}
	switch info.Role {
	case "user":
		// The server also re-publishes earlier messages; only the ones
		// posted into this turn must be answered before it ends.
		if info.Time.Created >= t.since && !t.users[info.ID] {
			t.users[info.ID] = true
			t.userOrder = append(t.userOrder, info.ID)
		}
	case "assistant":
		if !t.users[info.ParentID] {
			return
		}
		t.answered[info.ParentID] = true
		if info.Error != nil && info.Error.Name != abortedError {
			t.errText = info.Error.text()
		}
	}
}

func (s *session) partUpdated(p part) {
	s.mu.Lock()
	if s.turn == nil || s.roles[p.MessageID] == "user" {
		s.mu.Unlock()
		return
	}
	key := partKey{p.MessageID, p.ID}
	st := s.parts[key]
	if st == settledPart {
		s.mu.Unlock()
		return
	}
	if p.Type == "step-finish" {
		s.observeStep(key, p.Tokens)
		s.mu.Unlock()
		return
	}
	if st == nil {
		st = &partState{}
		s.parts[key] = st
	}
	s.mu.Unlock()

	switch p.Type {
	case "text":
		s.streamText(st, p.MessageID, "agent_message_chunk", p.Text)
	case "reasoning":
		s.streamText(st, p.MessageID, "agent_thought_chunk", p.Text)
	case "tool":
		s.toolUpdated(st, p)
	}
}

func (s *session) partDelta(messageID, partID, delta string) {
	s.mu.Lock()
	st := s.parts[partKey{messageID, partID}]
	if s.turn == nil || s.roles[messageID] == "user" || st == nil || st == settledPart || st.kind == "" || delta == "" {
		s.mu.Unlock()
		return
	}
	st.emitted += delta
	kind := st.kind
	s.mu.Unlock()
	s.emitChunk(messageID, kind, delta)
}

// streamText forwards the part's text not yet sent as deltas.
func (s *session) streamText(st *partState, messageID, kind, text string) {
	s.mu.Lock()
	st.kind = kind
	var suffix string
	if strings.HasPrefix(text, st.emitted) {
		suffix = text[len(st.emitted):]
		st.emitted = text
	}
	s.mu.Unlock()
	if suffix != "" {
		s.emitChunk(messageID, kind, suffix)
	}
}

func (s *session) toolUpdated(st *partState, p part) {
	if p.State == nil || p.State.Status == "pending" {
		return
	}
	s.mu.Lock()
	first := !st.started
	st.started = true
	s.openTools[p.CallID] = true
	if p.State.Status == "completed" || p.State.Status == "error" {
		delete(s.openTools, p.CallID)
	}
	s.mu.Unlock()
	if first {
		update := map[string]any{"sessionUpdate": "tool_call", "toolCallId": p.CallID, "title": p.Tool, "status": "in_progress"}
		provider.MarkDispatch(update, p.Tool)
		if p.Tool != "task" && len(p.State.Input) > 0 && string(p.State.Input) != "{}" {
			update["rawInput"] = p.State.Input
		}
		s.emitUpdate(update)
	}
	var status, text string
	switch p.State.Status {
	case "completed":
		status, text = "completed", renderOutput(p.State.Output)
	case "error":
		status, text = "failed", renderOutput(p.State.Error)
	default:
		return
	}
	update := map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": p.CallID, "status": status}
	if p.Tool != "task" && text != "" {
		update["content"] = []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": text}}}
	}
	s.emitUpdate(update)
}

func renderOutput(v any) string {
	switch out := v.(type) {
	case nil:
		return ""
	case string:
		return out
	default:
		b, _ := json.Marshal(out)
		return string(b)
	}
}

func (s *session) turnError(e *errorInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.turn
	if t == nil || e == nil {
		return
	}
	if e.Name == abortedError {
		t.aborted = true
		return
	}
	t.errText = e.text()
}

// idle settles the turn once every prompt posted into it was answered; a
// steer that has not been picked up yet keeps it open for the next run.
func (s *session) idle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.compact; r != nil && (r.observed || r.state != "") {
		select {
		case r.idle <- struct{}{}:
		default:
		}
	}
	if t := s.turn; t != nil {
		t.idleSeen = true
		s.settleLocked(t)
	}
}

func (s *session) settleLocked(t *activeTurn) {
	if t.settled || !t.idleSeen {
		return
	}
	if !t.aborted && t.errText == "" {
		if !t.busy || len(t.userOrder) < t.posted {
			return
		}
		for _, id := range t.userOrder {
			if !t.answered[id] {
				return
			}
		}
	}
	t.settled = true
	close(t.done)
}

// answer replies to a permission or question request of this session or one
// of its subagents. Sessions run with every permission allowed and the
// question tool denied, so these are a fallback that keeps a turn from
// waiting on a prompt no one answers.
func (s *session) answer(props json.RawMessage, pathFormat string, body any) {
	var p struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(props, &p) != nil || p.ID == "" {
		return
	}
	go func() {
		if err := s.srv.call(context.Background(), http.MethodPost, sprintfPath(pathFormat, p.ID), body, nil); err != nil {
			log.Printf("opencode: answering request %s failed: %v", p.ID, err)
		}
	}()
}

func (s *session) emitChunk(messageID, kind, text string) {
	if kind == "agent_message_chunk" {
		s.emitUpdate(provider.MessageChunk(messageID, text))
		return
	}
	s.emitUpdate(provider.ChunkUpdate(kind, text))
}

func (s *session) emitUpdate(update map[string]any) { s.emit(provider.UpdateFrame(s.id, update)) }

func (s *session) emitError(text string) { s.emit(provider.ErrorFrame(text)) }

func (s *session) emitPromptDone(stopReason string, usage map[string]provider.TokenUsage, partial bool) {
	s.emit(provider.PromptDoneFrame(s.id, stopReason, usage, partial))
}

func (s *session) emit(frame map[string]any) { provider.SendFrame(s.onEventFrame, frame) }
