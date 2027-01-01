package codex

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"backend/internal/provider"
)

// Optional attribution must not cause unbounded buffering or RPC fan-out.
const (
	maxPendingChildReports = 128
	maxChildHistoryReads   = 32
)

// Only an explicit parent confirms the child thread. Thread settings are
// mutable, so use the resolved model on the activity itself.
type childThread struct {
	ID       string `json:"id"`
	ParentID string `json:"parentThreadId"`
	Nickname string `json:"agentNickname"`
	Role     string `json:"agentRole"`
	Path     string `json:"path"`
}

func (child *childRun) identify(th childThread) {
	child.name = firstNonEmpty(child.name, th.Nickname, th.Role)
	child.path = firstNonEmpty(th.Path, child.path)
}

func (s *session) noteChildThread(th childThread) {
	t := s.currentTurn(turnRef{})
	if t == nil || th.ParentID == "" || th.ParentID != s.threadID || th.ID == "" || th.ID == s.threadID {
		return
	}
	t.childrenMu.Lock()
	defer t.childrenMu.Unlock()
	if t.childrenClosed {
		return
	}
	if child, ok := t.children[th.ID]; ok {
		previousName := child.name
		child.identify(th)
		t.children[th.ID] = child
		if child.name != previousName {
			s.emitChild(provider.SubagentEvent{ID: th.ID, RunID: child.runID, Name: child.name})
		}
		return
	}
	if len(t.childThreads) >= maxPendingChildReports {
		return
	}
	if t.childThreads == nil {
		t.childThreads = make(map[string]childThread)
	}
	t.childThreads[th.ID] = th
}

// childRun belongs to a single parent turn. A follow-up can wake the same
// thread, so the terminal status of its previous run must remain intact.
type childRun struct {
	runID, name, status       string
	model, effort, path       string
	answered, historyEligible bool
}

// Usage notifications can precede the parent activity. Keep only bounded
// numeric snapshots. Reading a unique child turn with the matching root,
// thread and native turn ID is required before publishing any of them.
func (t *activeTurn) observeChildUsage(ref turnRef, total, last usageSnapshot) {
	t.childrenMu.Lock()
	defer t.childrenMu.Unlock()
	if t.childrenClosed {
		return
	}
	if t.childUsage == nil {
		t.childUsage = make(map[turnRef]turnUsage)
	}
	u, seen := t.childUsage[ref]
	if !seen && len(t.childUsage) >= maxPendingChildReports {
		return
	}
	u.observe(total, last)
	t.childUsage[ref] = u
}

func childStatus(status string) string {
	switch status {
	case "pendingInit", "running", "started", "interacted":
		return "running"
	case "completed":
		return "completed"
	case "interrupted":
		return "cancelled"
	case "failed", "errored", "declined":
		return "failed"
	default:
		return "unknown"
	}
}

type childActivity struct {
	threadID, itemID, kind string
}

func (item threadItem) startsChild() bool {
	return item.Tool == "spawnAgent" || item.Tool == "followupTask" || item.Tool == "sendInput"
}

func (t *activeTurn) collabTargets(item *threadItem) map[string]string {
	runs := make(map[string]string)
	for _, id := range item.ReceiverThreadIDs {
		runs[id] = t.children[id].runID
	}
	for id := range item.AgentsStates {
		runs[id] = t.children[id].runID
	}
	if len(runs) == 0 && item.Tool == "wait" {
		for id, child := range t.children {
			runs[id] = child.runID
		}
	}
	return runs
}

// Bind each outstanding call to the runs it observed. A nil entry marks a
// completed call, including calls for which only the completion was received.
// Filter before both the stop/wait bookkeeping and the visible transcript.
func (t *activeTurn) prepareCollab(item *threadItem, completed bool) bool {
	t.childrenMu.Lock()
	defer t.childrenMu.Unlock()
	if item.ID == "" || t.childrenClosed {
		return false
	}
	if t.collabs == nil {
		t.collabs = make(map[string]map[string]string)
	}
	runs, seen := t.collabs[item.ID]
	if seen && (runs == nil || !completed) {
		return false
	}
	if !completed {
		t.collabs[item.ID] = t.collabTargets(item)
		// A wait can start with a snapshot from before the last dispatch.
		if item.Tool == "wait" {
			item.AgentsStates = nil
		}
	} else {
		t.collabs[item.ID] = nil
		if seen && item.Tool != "spawnAgent" {
			for id := range item.AgentsStates {
				if runs[id] != t.children[id].runID {
					delete(item.AgentsStates, id)
				}
			}
			item.ReceiverThreadIDs = slices.DeleteFunc(item.ReceiverThreadIDs, func(id string) bool {
				run, bound := runs[id]
				return bound && run != t.children[id].runID
			})
		}
	}
	// A dispatch acknowledgement can still contain the previous answer.
	// Only an accepted dispatch wakes a thread. A subsequent wait supplies
	// the outcome, and steering a running thread keeps its existing run.
	if item.Tool == "sendInput" || item.Tool == "followupTask" {
		item.AgentsStates = nil
		if !completed || item.Status != "completed" {
			item.ReceiverThreadIDs = nil
		}
	}
	return true
}

// childUpdates handles only parent-reported relationships. An unrelated
// thread's own notifications are never routed into the current turn.
func (s *session) childUpdates(t *activeTurn, item threadItem) {
	t.childrenMu.Lock()
	defer t.childrenMu.Unlock()
	if t.childrenClosed || t.id == "" {
		return
	}
	if t.children == nil {
		t.children = make(map[string]childRun)
	}
	var updates []provider.SubagentEvent
	if item.Type == "subAgentActivity" {
		// A replay of an earlier completion must not end a later run.
		if item.ID == "" || item.AgentThreadID == "" {
			return
		}
		if t.activities == nil {
			t.activities = make(map[childActivity]bool)
		}
		key := childActivity{item.AgentThreadID, item.ID, item.Kind}
		if t.activities[key] {
			return
		}
		t.activities[key] = true
		updates = append(updates, t.childUpdate(item, item.AgentThreadID, item.Kind, ""))
	} else {
		// A single wait reports many agents. Its own completion is not
		// evidence of success for any of its targets.
		for _, id := range slices.Sorted(maps.Keys(item.AgentsStates)) {
			state := item.AgentsStates[id]
			updates = append(updates, t.childUpdate(item, id, state.Status, state.Message))
		}
		if item.startsChild() {
			for _, id := range item.ReceiverThreadIDs {
				if _, ok := item.AgentsStates[id]; !ok {
					updates = append(updates, t.childUpdate(item, id, "running", ""))
				}
			}
		}
	}
	for _, ev := range updates {
		s.emitChild(ev)
	}
}

func (t *activeTurn) childUpdate(item threadItem, id, status, message string) provider.SubagentEvent {
	child, known := t.children[id]
	activity := item.Type == "subAgentActivity"
	start := item.Kind == "started" || item.Kind == "interacted" || item.startsChild()
	if id == "" || !known && !activity && !start {
		return provider.SubagentEvent{}
	}
	if !activity && !known && !slices.Contains(item.ReceiverThreadIDs, id) {
		return provider.SubagentEvent{}
	}
	state := childStatus(status)
	if known && child.status != "running" && child.status != "unknown" {
		if start && item.ID != "" && item.ID != child.runID {
			child = childRun{name: child.name}
		} else if state != child.status || child.answered || message == "" {
			return provider.SubagentEvent{}
		}
	}
	// Interacting with a running v2 child can steer its only turn. Keep
	// the single-turn check below for that case. A wake after a terminal
	// state resets childRun above and must never reuse the old answer.
	if !known {
		child.historyEligible = activity && item.Kind == "started"
	} else if start && (!activity || item.Kind != "interacted" || child.status != "running") {
		child.historyEligible = false
	}
	if child.runID == "" {
		child.runID = item.ID
	}
	if activity {
		child.name = firstNonEmpty(strings.TrimPrefix(item.AgentPath, "/root/"), child.name)
		if item.Kind == "started" {
			child.model, child.effort = item.Model, item.ReasoningEffort
		}
	}
	if th, ok := t.childThreads[id]; ok {
		child.identify(th)
	}
	delete(t.childThreads, id)
	if state != "completed" {
		message = ""
	}
	child.status = state
	child.answered = child.answered || message != ""
	previous := t.children[id]
	t.children[id] = child
	previous.historyEligible = child.historyEligible
	if previous == child {
		return provider.SubagentEvent{}
	}
	return provider.SubagentEvent{ID: id, RunID: child.runID, Name: child.name, Status: state, Result: message,
		ModelID: child.model, ReasoningEffort: child.effort}
}

func (s *session) emitChild(ev provider.SubagentEvent) {
	if ev.ID == "" || ev.ID == s.threadID {
		return
	}
	ev.Backend = provider.Codex
	if update := provider.SubagentUpdate(ev, s.env...); update != nil {
		s.emitUpdate(update)
	}
}

// finishChildren snapshots the turn before prompt_done. Multi-agent v2
// activities carry no answer. Read only the latest turn for each such child,
// sharing one small budget across all reads. Unsupported or missing history
// must never fail the parent's prompt.
func (s *session) finishChildren(ctx context.Context, t *activeTurn, readResults bool) {
	t.childrenMu.Lock()
	t.childrenClosed = true
	children := t.children
	t.childrenMu.Unlock()
	if len(children) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	// A slow lookup must not consume the entire deadline before the next
	// sibling even starts. Emit on the prompt goroutine in stable order.
	type report struct {
		event provider.SubagentEvent
		steps []provider.SubagentEvent
	}
	var reports []*report
	var reads sync.WaitGroup
	slots := make(chan struct{}, 4)
	remaining := maxChildHistoryReads
	for _, id := range slices.Sorted(maps.Keys(children)) {
		child := children[id]
		if child.answered || child.status == "failed" || child.status == "cancelled" {
			continue
		}
		r := &report{event: provider.SubagentEvent{ID: id, RunID: child.runID, Status: child.status}}
		reports = append(reports, r)
		ev := &r.event
		if ev.Status == "running" {
			ev.Status = "unknown"
		}
		if readResults && child.historyEligible && remaining > 0 && ctx.Err() == nil {
			remaining--
			reads.Go(func() {
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
				case <-ctx.Done():
					return
				}
				if ctx.Err() != nil {
					return
				}
				raw, err := s.conn.Call(ctx, "thread/turns/list", map[string]any{"threadId": id, "itemsView": "full", "limit": 1})
				if err != nil {
					return
				}
				var turnID string
				r.steps, turnID = t.readChildReply(raw, ev)
				if turnID == "" || child.path == "" || ctx.Err() != nil {
					return
				}
				if usage := s.childTurnUsage(child.path, id, turnID, t.id); usage != nil {
					ev.Usage = usage
				}
			})
		}
	}
	reads.Wait()
	for _, r := range reports {
		for _, step := range r.steps {
			s.emitChild(step)
		}
		ev := r.event
		if ev.Result != "" || ev.Status != children[ev.ID].status || ev.Usage != nil || ev.DurationMs != nil || !ev.StartedAt.IsZero() || !ev.EndedAt.IsZero() {
			s.emitChild(ev)
		}
	}
}

// Parse only the fields needed for a public answer and tool summary.
type childItem struct {
	ID, Type, Text, Phase, Status string
	ExitCode                      *int `json:"exitCode"`
	Moderation                    *struct {
		Moderated bool
		Display   *struct{ Mode string }
	}
}

// readChildReply never imports user prompts, tool input, internal reasoning,
// hidden messages, or the result of an unrelated turn from a reused thread.
func (t *activeTurn) readChildReply(raw json.RawMessage, ev *provider.SubagentEvent) ([]provider.SubagentEvent, string) {
	var page struct {
		NextCursor string `json:"nextCursor"`
		Data       []struct {
			ID          string      `json:"id"`
			RootTurnID  string      `json:"rootTurnId"`
			Status      string      `json:"status"`
			StartedAt   int64       `json:"startedAt"`
			CompletedAt int64       `json:"completedAt"`
			DurationMs  *int64      `json:"durationMs"`
			Items       []childItem `json:"items"`
		}
	}
	if t.id == "" || json.Unmarshal(raw, &page) != nil || page.NextCursor != "" || len(page.Data) != 1 || page.Data[0].RootTurnID != t.id {
		return nil, ""
	}
	turn := page.Data[0]
	state := childStatus(turn.Status)
	if ev.Status != "" && ev.Status != "unknown" && ev.Status != "running" && ev.Status != state {
		return nil, ""
	}
	if state == "completed" || state == "failed" || state == "cancelled" {
		ev.Status = state
	}
	if turn.Status != "completed" {
		return nil, ""
	}
	if turn.StartedAt > 0 {
		ev.StartedAt = time.Unix(turn.StartedAt, 0)
	}
	if turn.CompletedAt > 0 && turn.CompletedAt >= turn.StartedAt {
		ev.EndedAt = time.Unix(turn.CompletedAt, 0)
	}
	if turn.DurationMs != nil && *turn.DurationMs >= 0 {
		ev.DurationMs = turn.DurationMs
	}
	// A nonzero inferred baseline can mean inherited context or missed
	// requests within this very turn. Only the completed rollout can
	// resolve that ambiguity. Never report the last request as the turn.
	u := t.childUsage[turnRef{ThreadID: ev.ID, TurnID: turn.ID}]
	if !u.partial && u.initial != nil && *u.initial == (provider.TokenUsage{}) {
		ev.Usage = u.latest
	}
	for _, item := range slices.Backward(turn.Items) {
		if item.Type != "agentMessage" || item.Phase != "" && item.Phase != "final_answer" {
			continue
		}
		if m := item.Moderation; m != nil && (m.Moderated || m.Display != nil && m.Display.Mode != "show") {
			return nil, turn.ID
		}
		ev.Result = item.Text
		break
	}
	return childSteps(turn.Items, ev), turn.ID
}

func childSteps(items []childItem, ev *provider.SubagentEvent) []provider.SubagentEvent {
	var steps []provider.SubagentEvent
	for _, item := range items {
		if item.ID == "" {
			continue
		}
		step := provider.SubagentEvent{ID: ev.ID, RunID: ev.RunID, ToolID: item.ID, ToolStatus: childStatus(item.Status)}
		switch item.Type {
		case "commandExecution":
			step.ToolTitle = "shell"
			if item.ExitCode != nil {
				step.ToolOutput = "exit=" + strconv.Itoa(*item.ExitCode)
			}
		case "fileChange", "mcpToolCall", "dynamicToolCall":
			step.ToolTitle = item.Type
		default:
			continue
		}
		steps = append(steps, step)
		if len(steps) == 32 {
			break
		}
	}
	return steps
}
