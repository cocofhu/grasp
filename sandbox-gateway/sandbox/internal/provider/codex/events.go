package codex

import (
	"encoding/json"
	"log"
	"strings"

	"backend/internal/provider"
)

type notification struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type turnRef struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
}

type turnError struct {
	Message string `json:"message"`
}

type threadItem struct {
	ID               string           `json:"id"`
	Type             string           `json:"type"`
	Text             string           `json:"text"`
	Command          string           `json:"command"`
	AggregatedOutput *string          `json:"aggregatedOutput"`
	Status           string           `json:"status"`
	Server           string           `json:"server"`
	Tool             string           `json:"tool"`
	Arguments        json.RawMessage  `json:"arguments"`
	Result           json.RawMessage  `json:"result"`
	ContentItems     []toolOutputItem `json:"contentItems"`
	Success          *bool            `json:"success"`
	Error            *turnError       `json:"error"`
	Query            string           `json:"query"`
	Changes          []struct {
		Path string `json:"path"`
		Kind any    `json:"kind"`
	} `json:"changes"`
	Content []string `json:"content"`
	Summary []string `json:"summary"`
	// collabAgentToolCall: the agents a collab tool targets and their last
	// known status.
	SenderThreadID    string   `json:"senderThreadId"`
	ReceiverThreadIDs []string `json:"receiverThreadIds"`
	AgentsStates      map[string]struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	} `json:"agentsStates"`
	// subAgentActivity (multi-agent v2): a subagent thread started or ended.
	Kind            string `json:"kind"`
	AgentPath       string `json:"agentPath"`
	AgentThreadID   string `json:"agentThreadId"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoningEffort"`
}

// currentTurn returns the active turn when ref belongs to it. A notification
// that names another turn or thread is stale and ignored.
func (s *session) currentTurn(ref turnRef) *activeTurn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentTurnLocked(ref)
}

func (s *session) currentTurnLocked(ref turnRef) *activeTurn {
	t := s.turn
	if t == nil || (ref.ThreadID != "" && ref.ThreadID != s.threadID) {
		return nil
	}
	if t.compact && (ref.TurnID == "" || ref.ThreadID == "") {
		return nil
	}
	if t.id == "" || (ref.TurnID != "" && ref.TurnID != t.id) {
		return nil
	}
	return t
}

func (s *session) onNotification(raw json.RawMessage) error {
	var n notification
	if err := json.Unmarshal(raw, &n); err != nil {
		return err
	}
	// A resumed thread can still report usage from its previous turn.
	// Keep reading the pipe so that the start response can reach Prompt.
	s.mu.Lock()
	if t := s.turn; t != nil && t.pending != nil {
		t.pending = append(t.pending, n)
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	s.applyNotification(n)
	return nil
}

// bindTurn uses only the RPC response to identify the turn. Leave the
// queue open during replay so newer events cannot overtake earlier ones.
// Event callbacks may call back into the session, so run them unlocked.
func (s *session) bindTurn(t *activeTurn, id string) {
	s.mu.Lock()
	t.id = id
	for len(t.pending) != 0 {
		batch := t.pending
		t.pending = []notification{}
		s.mu.Unlock()
		for _, n := range batch {
			s.applyNotification(n)
		}
		s.mu.Lock()
	}
	t.pending = nil
	if t.bound != nil {
		close(t.bound)
	}
	s.mu.Unlock()
}

func (s *session) applyNotification(n notification) {
	if strings.HasPrefix(n.Method, "item/") {
		s.applyItem(n)
		return
	}
	switch n.Method {
	case "thread/name/updated":
		var p struct {
			ThreadID   string `json:"threadId"`
			ThreadName string `json:"threadName"`
		}
		if json.Unmarshal(n.Params, &p) != nil || p.ThreadID == "" {
			return
		}
		s.mu.Lock()
		// Only a prompt can carry a delayed title to the conversation.
		active := p.ThreadID == s.threadID && s.turn != nil && !s.turn.compact
		if p.ThreadID == s.threadID && !active {
			s.pendingTitles.Add(p.ThreadName)
		}
		s.mu.Unlock()
		if active && p.ThreadName != "" {
			s.emitUpdate(provider.TitleUpdate(p.ThreadName))
		}
	case "thread/started":
		var p struct {
			Thread childThread `json:"thread"`
		}
		if json.Unmarshal(n.Params, &p) == nil {
			s.noteChildThread(p.Thread)
		}
	case "turn/started":
		// thread/compact/start returns an empty receipt, unlike turn/start.
		// The first root turn after the exclusive dispatch supplies its id.
		var p struct {
			ThreadID string `json:"threadId"`
			Turn     struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		if json.Unmarshal(n.Params, &p) == nil && p.ThreadID == s.threadID {
			s.mu.Lock()
			if t := s.turn; t != nil && t.compact && t.id == "" {
				t.id = p.Turn.ID
			}
			s.mu.Unlock()
		}
	case "turn/completed":
		var p struct {
			ThreadID string `json:"threadId"`
			Turn     struct {
				ID     string     `json:"id"`
				Status string     `json:"status"`
				Error  *turnError `json:"error"`
			} `json:"turn"`
		}
		_ = json.Unmarshal(n.Params, &p)
		if t := s.currentTurn(turnRef{ThreadID: p.ThreadID, TurnID: p.Turn.ID}); t != nil {
			s.mu.Lock()
			t.platform = nil
			s.mu.Unlock()
			end := turnEnd{status: p.Turn.Status}
			if p.Turn.Error != nil {
				end.errText = p.Turn.Error.Message
			}
			select {
			case t.done <- end:
			default:
			}
		}
	case "thread/tokenUsage/updated":
		var p struct {
			turnRef
			TokenUsage struct {
				Total usageSnapshot `json:"total"`
				Last  usageSnapshot `json:"last"`
			} `json:"tokenUsage"`
		}
		err := json.Unmarshal(n.Params, &p)
		// A resume can replay usage while openThread is binding threadID.
		// Choose the recipient under the same lock, then release it before
		// taking the child lock.
		var parent *activeTurn
		s.mu.Lock()
		if t := s.currentTurnLocked(p.turnRef); t != nil {
			if err != nil {
				t.usage.partial = true
			} else {
				t.usage.observe(p.TokenUsage.Total, p.TokenUsage.Last)
			}
		} else if err == nil && p.ThreadID != "" && p.ThreadID != s.threadID && p.TurnID != "" {
			parent = s.currentTurnLocked(turnRef{})
		}
		s.mu.Unlock()
		if parent != nil {
			parent.observeChildUsage(p.turnRef, p.TokenUsage.Total, p.TokenUsage.Last)
		}
	case "turn/plan/updated":
		var p struct {
			turnRef
			Plan []struct {
				Step   string `json:"step"`
				Status string `json:"status"`
			} `json:"plan"`
		}
		_ = json.Unmarshal(n.Params, &p)
		if s.currentTurn(p.turnRef) == nil {
			return
		}
		entries := make([]any, 0, len(p.Plan))
		for _, step := range p.Plan {
			entries = append(entries, map[string]any{"content": step.Step, "status": planStatus(step.Status), "priority": "medium"})
		}
		s.emitUpdate(map[string]any{"sessionUpdate": "plan", "entries": entries})
	case "error":
		var p struct {
			turnRef
			Error     turnError `json:"error"`
			WillRetry bool      `json:"willRetry"`
		}
		_ = json.Unmarshal(n.Params, &p)
		if p.WillRetry {
			log.Printf("codex: retryable error (app-server retries automatically): %s", p.Error.Message)
			return
		}
		if t := s.currentTurn(p.turnRef); t != nil {
			s.mu.Lock()
			t.errText = p.Error.Message
			s.mu.Unlock()
		}
	case "warning", "configWarning", "deprecationNotice":
		// Advisory only (e.g. fallback metadata for a custom model); the turn
		// is unaffected, so it never reaches the transcript as an error.
		log.Printf("codex: %s %s", n.Method, truncate(string(n.Params), 300))
	}
}

func (s *session) applyItem(n notification) {
	switch n.Method {
	case "item/reasoning/summaryPartAdded":
		// Each summary part opens with its own **headline**; without a blank
		// line the next part's headline runs into the previous paragraph.
		var p struct {
			turnRef
			ItemID       string `json:"itemId"`
			SummaryIndex int64  `json:"summaryIndex"`
		}
		_ = json.Unmarshal(n.Params, &p)
		t := s.currentTurn(p.turnRef)
		if t == nil || t.compact || p.SummaryIndex == 0 {
			return
		}
		s.mu.Lock()
		streamed := t.streamed[p.ItemID]
		s.mu.Unlock()
		if streamed {
			s.emitUpdate(map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": "\n\n"}})
		}
	case "item/agentMessage/delta", "item/reasoning/textDelta", "item/reasoning/summaryTextDelta":
		var p struct {
			turnRef
			ItemID string `json:"itemId"`
			Delta  string `json:"delta"`
		}
		_ = json.Unmarshal(n.Params, &p)
		t := s.currentTurn(p.turnRef)
		if t == nil || t.compact || p.Delta == "" {
			return
		}
		s.mu.Lock()
		t.streamed[p.ItemID] = true
		s.mu.Unlock()
		if n.Method == "item/agentMessage/delta" {
			s.emitUpdate(provider.MessageChunk(p.ItemID, p.Delta))
		} else {
			s.emitUpdate(provider.ChunkUpdate("agent_thought_chunk", p.Delta))
		}
	case "item/started", "item/completed":
		var p struct {
			turnRef
			Item threadItem `json:"item"`
		}
		err := json.Unmarshal(n.Params, &p)
		t := s.currentTurn(p.turnRef)
		if t == nil {
			return
		}
		s.mu.Lock()
		if t.compact {
			if n.Method == "item/completed" && p.Item.Type == "contextCompaction" {
				t.compacted = true
			}
			s.mu.Unlock()
			return
		}
		streamed := t.streamed[p.Item.ID]
		s.mu.Unlock()
		if p.Item.Type == "collabAgentToolCall" || p.Item.Type == "subAgentActivity" {
			if err != nil || !s.prepareChildItem(t, &p.Item, n.Method == "item/completed") {
				return
			}
			s.trackSubagents(p.Item)
			if p.ThreadID == s.threadID && p.TurnID == t.id {
				s.childUpdates(t, p.Item)
			}
		}
		if p.Item.Type == "dynamicToolCall" && strings.HasPrefix(p.Item.Tool, platformPrefix) {
			p.Item.normalizePlatformCall()
		}
		if n.Method == "item/started" {
			s.itemStarted(p.Item)
		} else {
			s.itemCompleted(p.Item, streamed)
		}
	}
}

func (s *session) prepareChildItem(t *activeTurn, item *threadItem, completed bool) bool {
	if item.SenderThreadID != "" && item.SenderThreadID != s.threadID || item.AgentThreadID == s.threadID {
		return false
	}
	return item.Type != "collabAgentToolCall" || t.prepareCollab(item, completed)
}

// trackSubagents follows the agents this thread spawned: through the collab
// tool calls that report on them, or with multi-agent v2 (the default for
// newer models) through subAgentActivity items, where "interacted" is a
// follow-up task that may wake an idle one. Whether one still runs is asked
// of the app-server when the turn ends.
func (s *session) trackSubagents(item threadItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if item.Type == "subAgentActivity" && (item.Kind == "started" || item.Kind == "interacted") && item.AgentThreadID != "" && item.AgentThreadID != s.threadID {
		s.subagents[item.AgentThreadID] = true
	}
	if item.startsChild() {
		for _, id := range item.ReceiverThreadIDs {
			if id != "" && id != s.threadID {
				s.subagents[id] = true
			}
		}
	}
	for id, state := range item.AgentsStates {
		if id == "" || id == s.threadID {
			continue
		}
		switch state.Status {
		case "pendingInit", "running":
			s.subagents[id] = true
		default:
			delete(s.subagents, id)
		}
	}
}

func (s *session) itemStarted(item threadItem) {
	if !isToolItem(item.Type) {
		return
	}
	update := map[string]any{"sessionUpdate": "tool_call", "toolCallId": item.ID, "title": toolTitle(item), "status": "in_progress"}
	if item.Type == "mcpToolCall" {
		provider.MarkDispatch(update, item.Tool)
	}
	if input := toolInput(item); input != nil {
		update["rawInput"] = input
	}
	s.emitUpdate(update)
}

func (s *session) itemCompleted(item threadItem, streamed bool) {
	switch item.Type {
	case "agentMessage":
		if !streamed && item.Text != "" {
			s.emitUpdate(provider.MessageChunk(item.ID, item.Text))
		}
	case "reasoning":
		text := strings.Join(append(append([]string(nil), item.Summary...), item.Content...), "\n\n")
		if !streamed && strings.TrimSpace(text) != "" {
			s.emitUpdate(map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": text}})
		}
	default:
		if !isToolItem(item.Type) {
			return
		}
		update := map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": item.ID, "status": toolStatus(item.Status)}
		if item.Type == "mcpToolCall" && provider.ExternalAction(item.Tool) != "" && item.Error == nil && len(item.Result) > 0 && string(item.Result) != "null" {
			var reply struct {
				IsError bool `json:"isError"`
			}
			if json.Unmarshal(item.Result, &reply) == nil && reply.IsError {
				update["status"] = "failed"
			}
			update["rawOutput"] = item.Result
		}
		if text := toolOutput(item); text != "" {
			update["content"] = []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": text}}}
		}
		s.emitUpdate(update)
	}
}

func isToolItem(kind string) bool {
	switch kind {
	case "commandExecution", "fileChange", "mcpToolCall", "dynamicToolCall", "webSearch", "collabAgentToolCall", "imageGeneration":
		return true
	}
	return false
}

func toolTitle(item threadItem) string {
	switch item.Type {
	case "commandExecution":
		if item.Command != "" {
			return item.Command
		}
	case "mcpToolCall":
		if item.Server != "" && item.Tool != "" {
			return item.Server + "/" + item.Tool
		}
	case "fileChange":
		if len(item.Changes) > 0 && item.Changes[0].Path != "" {
			return item.Changes[0].Path
		}
	case "webSearch":
		if item.Query != "" {
			return item.Query
		}
	}
	if item.Tool != "" {
		return item.Tool
	}
	return item.Type
}

func toolInput(item threadItem) json.RawMessage {
	switch {
	case item.Type == "collabAgentToolCall":
		return nil
	case item.Type == "commandExecution" && item.Command != "":
		b, _ := json.Marshal(map[string]string{"command": item.Command})
		return b
	case len(item.Arguments) > 0 && string(item.Arguments) != "null":
		return item.Arguments
	}
	return nil
}

func toolStatus(status string) string {
	switch status {
	case "failed", "declined":
		return "failed"
	}
	return "completed"
}

func toolOutput(item threadItem) string {
	if item.Type == "collabAgentToolCall" {
		return ""
	}
	if item.AggregatedOutput != nil && *item.AggregatedOutput != "" {
		return *item.AggregatedOutput
	}
	if item.Error != nil && item.Error.Message != "" {
		return item.Error.Message
	}
	if item.Type == "fileChange" {
		paths := make([]string, 0, len(item.Changes))
		for _, ch := range item.Changes {
			if ch.Path != "" {
				paths = append(paths, ch.Path)
			}
		}
		return strings.Join(paths, "\n")
	}
	if len(item.Result) > 0 && string(item.Result) != "null" {
		var r struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(item.Result, &r) == nil {
			var parts []string
			for _, c := range r.Content {
				if c.Text != "" {
					parts = append(parts, c.Text)
				}
			}
			return strings.Join(parts, "\n")
		}
	}
	return ""
}

func planStatus(status string) string {
	if status == "inProgress" {
		return "in_progress"
	}
	return status
}

func (s *session) emitUpdate(update map[string]any) { s.emit(provider.UpdateFrame(s.threadID, update)) }

func (s *session) emitError(text string) { s.emit(provider.ErrorFrame(text)) }

func (s *session) emitPromptDone(stopReason string, usage map[string]provider.TokenUsage, partial bool) {
	s.emit(provider.PromptDoneFrame(s.threadID, stopReason, usage, partial))
}

func (s *session) emit(frame map[string]any) { provider.SendFrame(s.onEvent, frame) }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
