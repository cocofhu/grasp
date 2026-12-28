package service

import (
	"bytes"
	"encoding/json"
	"strconv"
	"sync"

	"github.com/cocofhu/grasp/link"
)

// eventLog 线程安全的事件日志追加缓冲。
// 记录所有广播给前端的 op:event 载荷，刷新页面后一次性下发供前端重放；不做条数截断，保留完整会话上下文。
type eventLog struct {
	mu      sync.Mutex
	entries []logEntry
	// Index the same immutable envelopes by operation within this chat.
	turns   map[string]*turnLog
	pending int
}

type logEntry struct {
	op  string
	raw json.RawMessage
}

type turnLog struct {
	terminal int
	replyID  string
	last     int
	frames   []json.RawMessage
}

// append 追加一条事件（已序列化的 JSON）。
func (l *eventLog) append(raw json.RawMessage, op string) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if link.IsTurnOperation(op) {
		if l.turns == nil {
			l.turns = make(map[string]*turnLog)
		}
		turn := l.turns[op]
		if turn == nil {
			turn = &turnLog{}
			l.turns[op] = turn
		}
		// The source assigns positions before the first broadcast. The
		// receipt and live readers share this exact immutable envelope.
		turn.last++
		body := bytes.Clone(raw[:len(raw)-1])
		body = append(body, `,"turnSeq":`...)
		body = strconv.AppendInt(body, int64(turn.last), 10)
		raw = append(body, '}')
		if turn.replyID != "" {
			// Late notifications cannot recreate a released result.
			return raw
		}
		turn.frames = append(turn.frames, raw)
		if turn.terminal == 0 && isCompletion(raw) {
			turn.terminal = turn.last
			l.pending++
		}
	}
	l.entries = append(l.entries, logEntry{op, raw})
	return raw
}

// A cursor beyond this operation cannot authenticate an empty suffix.
func (l *eventLog) suffix(id string, after int) ([]json.RawMessage, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	turn := l.turns[id]
	if turn == nil {
		return nil, after == 0
	}
	if turn.replyID != "" || after < 0 || after > turn.last {
		return nil, false
	}
	return turn.frames[after:turn.last:turn.last], true
}

// snapshot 返回当前所有事件的副本（按时间顺序）。
func (l *eventLog) snapshot() []json.RawMessage {
	l.mu.Lock()
	cp := make([]json.RawMessage, len(l.entries))
	for i, entry := range l.entries {
		cp[i] = entry.raw
	}
	l.mu.Unlock()
	return cp
}

// clear 清空日志（Agent 重启 / 新会话时调用）。
func (l *eventLog) clear() {
	l.mu.Lock()
	l.entries = nil
	// A provider reset is not a delivery receipt.
	for id, turn := range l.turns {
		if turn.terminal == 0 {
			delete(l.turns, id)
		}
	}
	l.mu.Unlock()
}

// EventLogRecentTurns 返回最近 n 轮对话的事件，以及总轮次数。
// 一轮以 prompt_begin 为界。返回 (events, totalTurns, hasMore)。
func (b *Bridge) EventLogRecentTurns(n int) ([]json.RawMessage, int, bool) {
	return recentTurns(b.evLog.snapshot(), n)
}

func recentTurns(all []json.RawMessage, n int) ([]json.RawMessage, int, bool) {
	if n <= 0 {
		n = 10
	}
	turns := splitEventsByTurn(all)
	total := len(turns)
	if total <= n {
		return all, total, false
	}
	start := total - n
	var result []json.RawMessage
	for _, t := range turns[start:] {
		result = append(result, t...)
	}
	return result, total, true
}

// EventLogTurnsBefore 返回第 beforeTurn 轮之前的 n 轮事件。
// beforeTurn 从 0 开始计数（即第 0 轮是最早的轮次）。
func (b *Bridge) EventLogTurnsBefore(beforeTurn, n int) ([]json.RawMessage, bool) {
	all := b.evLog.snapshot()
	if n <= 0 {
		n = 10
	}
	turns := splitEventsByTurn(all)
	if beforeTurn <= 0 || beforeTurn > len(turns) {
		return nil, false
	}
	end := beforeTurn
	start := end - n
	if start < 0 {
		start = 0
	}
	var result []json.RawMessage
	for _, t := range turns[start:end] {
		result = append(result, t...)
	}
	hasMore := start > 0
	return result, hasMore
}

// splitEventsByTurn 按 prompt_begin 切分事件为轮次。
func splitEventsByTurn(events []json.RawMessage) [][]json.RawMessage {
	if len(events) == 0 {
		return nil
	}
	var turns [][]json.RawMessage
	var current []json.RawMessage
	for _, ev := range events {
		if isPromptBegin(ev) {
			if len(current) > 0 {
				turns = append(turns, current)
			}
			current = []json.RawMessage{ev}
		} else {
			current = append(current, ev)
		}
	}
	if len(current) > 0 {
		turns = append(turns, current)
	}
	return turns
}

func isPromptBegin(raw json.RawMessage) bool {
	var frame struct {
		Data struct{ Type string }
	}
	return json.Unmarshal(raw, &frame) == nil && frame.Data.Type == "prompt_begin"
}
