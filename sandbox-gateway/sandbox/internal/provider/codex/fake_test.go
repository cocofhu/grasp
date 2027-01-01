package codex

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestFakeAppServer is the app-server the tests talk to: it runs only as a
// helper process (GRASP_FAKE_CODEX=1) and scripts each turn by a keyword in
// the prompt text.
func TestFakeAppServer(t *testing.T) {
	if os.Getenv("GRASP_FAKE_CODEX") != "1" {
		return
	}
	if args := os.Getenv("GRASP_FAKE_CODEX_ARGS"); args != "" {
		_ = os.WriteFile(args, []byte(strings.Join(os.Args, "\n")), 0o600)
	}
	runFakeAppServer()
	os.Exit(0)
}

type fakeServer struct {
	mu         sync.Mutex
	out        *bufio.Writer
	thread     string
	turn       string
	mode       string
	n          int
	helloCount int64
	// childReads counts thread/read calls for the "spawn" subagent, which
	// stays active for the first two; a "stubborn" one stays active until its
	// turn is interrupted. With "broken" the parent turn then fails.
	childReads              int
	childStubborn, childOff bool
	// childCalls counts every thread/read of child-1, including failed ones.
	childCalls int
	// lastTurn is the most recent turn; steered the clientUserMessageIds it
	// recorded.
	lastTurn string
	steered  []string
}

func (f *fakeServer) childActive() bool {
	return !f.childOff && (f.childReads <= 2 || f.childStubborn)
}

func (f *fakeServer) send(v any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, _ := json.Marshal(v)
	_, _ = f.out.Write(append(b, '\n'))
	_ = f.out.Flush()
}

func (f *fakeServer) notify(method string, params map[string]any) {
	if _, ok := params["threadId"]; !ok {
		params["threadId"] = f.thread
	}
	f.send(map[string]any{"method": method, "params": params})
}

func (f *fakeServer) item(method string, item map[string]any) {
	f.notify(method, map[string]any{"turnId": f.turn, "item": item})
}

func (f *fakeServer) usage(totalIn, totalOut, lastIn, lastOut, totalCached, lastCached int64) {
	f.notify("thread/tokenUsage/updated", map[string]any{"turnId": f.turn, "tokenUsage": map[string]any{
		"total": map[string]any{"inputTokens": totalIn, "outputTokens": totalOut, "cachedInputTokens": totalCached},
		"last":  map[string]any{"inputTokens": lastIn, "outputTokens": lastOut, "cachedInputTokens": lastCached},
	}})
}

func (f *fakeServer) complete(status string, errText string) {
	turn := map[string]any{"id": f.turn, "status": status}
	if errText != "" {
		turn["error"] = map[string]any{"message": errText}
	}
	f.notify("turn/completed", map[string]any{"turn": turn})
	f.turn, f.mode = "", ""
}

func runFakeAppServer() {
	f := &fakeServer{out: bufio.NewWriter(os.Stdout), thread: "thread-new"}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				ThreadID    string `json:"threadId"`
				TurnID      string `json:"turnId"`
				Model       string `json:"model"`
				ServiceTier string `json:"serviceTier"`
				Source      string `json:"threadSource"`
				ClientMsgID string `json:"clientUserMessageId"`
				Input       []struct {
					Text string `json:"text"`
				} `json:"input"`
				ExcludeTurns bool            `json:"excludeTurns"`
				DynamicTools json.RawMessage `json:"dynamicTools"`
				Config       json.RawMessage `json:"config"`
			} `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(in.Bytes(), &msg) != nil {
			continue
		}
		reply := func(result any) { f.send(map[string]any{"id": msg.ID, "result": result}) }
		text := ""
		if len(msg.Params.Input) > 0 {
			text = msg.Params.Input[0].Text
		}
		switch msg.Method {
		case "initialize":
			reply(map[string]any{"userAgent": os.Getenv("GRASP_FAKE_CODEX_UA")})
		case "initialized":
		case "thread/start":
			if os.Getenv("GRASP_FAKE_CODEX_REJECT_DYNAMIC") != "" && (msg.Params.DynamicTools != nil || msg.Params.Config != nil) {
				f.send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32602, "message": "unsupported dynamic tool schema"}})
				continue
			}
			if path := os.Getenv("GRASP_FAKE_CODEX_START_SOURCE"); path != "" {
				_ = os.WriteFile(path, []byte(msg.Params.Source), 0o600)
			}
			reply(map[string]any{"thread": map[string]any{"id": f.thread}, "model": "fake-model"})
		case "thread/resume":
			if msg.Params.ThreadID == "thread-gone" {
				f.send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32600, "message": "no rollout found for thread id thread-gone"}})
				continue
			}
			if msg.Params.ThreadID == "thread-unreadable" {
				f.send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32603, "message": "failed to read rollout"}})
				continue
			}
			if path := os.Getenv("GRASP_FAKE_CODEX_RESUME_MODEL"); path != "" {
				_ = os.WriteFile(path, []byte(msg.Params.Model+" "+msg.Params.ServiceTier), 0o600)
			}
			f.thread = msg.Params.ThreadID
			thread := map[string]any{"id": f.thread}
			if f.thread == "thread-long" && !msg.Params.ExcludeTurns {
				// The full history exceeds the ACP reader's 4 MiB line limit.
				item := map[string]any{"type": "agentMessage", "text": strings.Repeat("x", 4<<20)}
				thread["turns"] = []any{map[string]any{"id": "old", "items": []any{item}}}
			}
			reply(map[string]any{"thread": thread, "model": "fake-model"})
			if f.thread == "resume-usage" {
				f.turn = "previous"
				f.usage(250, 50, 150, 30, 0, 0)
			}
		case "config/read":
			config := map[string]any{"model": nil, "service_tier": nil}
			if entry := os.Getenv("GRASP_FAKE_CODEX_MCP"); entry != "" {
				config["mcp_servers"] = map[string]any{"grasp-tool": json.RawMessage(entry)}
			}
			for i, arg := range os.Args {
				if arg != "-c" || i+1 == len(os.Args) {
					continue
				}
				if key, value, ok := strings.Cut(os.Args[i+1], "="); ok && (key == "model" || key == "service_tier") {
					config[key] = strings.Trim(value, `"`)
				}
			}
			reply(map[string]any{"config": config})
		case "thread/fork":
			f.thread = "fork-" + msg.Params.ThreadID
			reply(map[string]any{"thread": map[string]any{"id": f.thread}})
		case "thread/read":
			if msg.Params.ThreadID == "thread-gone" {
				f.send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32600, "message": "thread not loaded: thread-gone"}})
				continue
			}
			status := "idle"
			if msg.Params.ThreadID == "gone-1" {
				f.send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32600, "message": "thread not found: gone-1"}})
				continue
			}
			if msg.Params.ThreadID == "child-1" {
				f.childCalls++
				if os.Getenv("GRASP_FAKE_CODEX_CHILD_READ_FAIL") == strconv.Itoa(f.childCalls) {
					f.send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32603, "message": "Internal error"}})
					continue
				}
				f.childReads++
				if os.Getenv("GRASP_FAKE_CODEX_EXIT_ON_CHILD_READ") == strconv.Itoa(f.childReads) {
					os.Exit(0)
				}
				if f.childActive() {
					status = "active"
				}
			}
			reply(map[string]any{"thread": map[string]any{"id": msg.Params.ThreadID, "path": filepath.Join(os.Getenv("CODEX_HOME"), "sessions", msg.Params.ThreadID+".jsonl"), "status": map[string]any{"type": status}}})
		case "model/list":
			reply(map[string]any{"data": []any{map[string]any{"id": "fake-other"}, map[string]any{"id": "fake-default", "isDefault": true}}})
		case "thread/compact/start":
			if msg.Params.ThreadID != f.thread || len(msg.Params.Input) > 0 {
				reply(nil)
				continue
			}
			mode := os.Getenv("GRASP_FAKE_COMPACT")
			if mode == "unsupported" {
				f.send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
				continue
			}
			f.turn = "compression"
			f.notify("thread/name/updated", map[string]any{"threadId": "child", "threadName": "Child title"})
			f.notify("thread/name/updated", map[string]any{"threadName": "Late title"})
			f.notify("turn/started", map[string]any{"threadId": "child", "turn": map[string]any{"id": "child"}})
			f.notify("turn/started", map[string]any{"turn": map[string]any{"id": f.turn}})
			f.notify("item/completed", map[string]any{"turnId": "stale", "item": map[string]any{"type": "contextCompaction"}})
			if mode == "wait" {
				reply(map[string]any{})
				continue
			}
			if mode != "missing" {
				f.item("item/completed", map[string]any{"id": "c", "type": "contextCompaction"})
			}
			if mode == "failure" {
				f.complete("failed", "HTTP 400")
			} else {
				f.complete("completed", "")
			}
			reply(map[string]any{})
		case "turn/start":
			f.n++
			f.turn = fmt.Sprintf("turn-%d", f.n)
			f.lastTurn, f.steered = f.turn, nil
			if text == "missing-turn-id" {
				reply(map[string]any{"turn": map[string]any{}})
				continue
			}
			if strings.Contains(text, "resume-usage") {
				// thread/resume can report the previous turn after the
				// client has sent turn/start but before its response.
				f.notify("thread/tokenUsage/updated", map[string]any{"turnId": "previous"})
			}
			if strings.Contains(text, "early-events") {
				// Neither a stale completion nor a fast current reply
				// should race the handler that reads the start response.
				turn := f.turn
				f.turn = "previous"
				f.usage(900, 900, 900, 900, 0, 0)
				f.item("item/completed", map[string]any{"type": "agentMessage", "id": "old", "text": "stale"})
				f.complete("failed", "obsolete")
				f.turn = turn
				f.notify("turn/started", map[string]any{"turn": map[string]any{"id": turn}})
				f.play("hello")
				reply(map[string]any{"turn": map[string]any{"id": turn, "status": "inProgress"}})
				continue
			}
			if strings.Contains(text, "slowstart") {
				// The turn runs before its id reaches the client.
				time.Sleep(500 * time.Millisecond)
			}
			reply(map[string]any{"turn": map[string]any{"id": f.turn, "status": "inProgress"}})
			f.notify("turn/started", map[string]any{"turn": map[string]any{"id": f.turn}})
			f.play(text)
		case "turn/steer":
			if f.turn == "" {
				// Late, like a rejection racing the client's own turn/completed.
				time.Sleep(100 * time.Millisecond)
				f.send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32600, "message": "no active turn"}})
				continue
			}
			turn := f.turn
			if !strings.Contains(text, "lostreceipt") {
				f.steered = append(f.steered, msg.Params.ClientMsgID)
				f.item("item/completed", map[string]any{"type": "userMessage", "id": "u-" + msg.Params.ClientMsgID, "clientId": msg.Params.ClientMsgID})
				f.item("item/completed", map[string]any{"type": "agentMessage", "id": "steered", "text": "steered: " + text})
			}
			f.complete("completed", "")
			if strings.Contains(text, "receipt") {
				// The answer arrives after the client gave up on it.
				go func() { time.Sleep(time.Second); reply(map[string]any{"turnId": turn}) }()
				continue
			}
			reply(map[string]any{"turnId": turn})
		case "thread/turns/list":
			if msg.Params.ThreadID == "a-slow" {
				// Leave the first child pending while its siblings return.
				continue
			}
			if msg.Params.ThreadID == f.thread {
				items := []any{}
				for _, id := range f.steered {
					items = append(items, map[string]any{"type": "userMessage", "id": "u-" + id, "clientId": id})
				}
				reply(map[string]any{"data": []any{map[string]any{"id": f.lastTurn, "status": "completed", "items": items}}})
				continue
			}
			status := "completed"
			if msg.Params.ThreadID == "child-1" && f.childActive() {
				status = "inProgress"
			}
			reply(map[string]any{"data": []any{map[string]any{
				"id": msg.Params.ThreadID + "-turn", "status": status, "rootTurnId": f.lastTurn,
				"startedAt": 1700000000, "completedAt": 1700000009, "durationMs": 9123,
				"items": []any{map[string]any{"type": "agentMessage", "text": "checked", "phase": "final_answer"}},
			}}})
		case "turn/interrupt":
			if msg.Params.ThreadID == "child-1" {
				f.childOff = msg.Params.TurnID == "child-1-turn"
				reply(map[string]any{})
				continue
			}
			if path := os.Getenv("GRASP_FAKE_CODEX_INTERRUPTS"); path != "" {
				fh, _ := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
				_, _ = fmt.Fprintln(fh, msg.Params.TurnID)
				_ = fh.Close()
			}
			if f.mode == "hang" {
				continue
			}
			reply(map[string]any{})
			f.complete("interrupted", "")
		default:
			if len(msg.Result) > 0 {
				// A response to our server request ("ask" mode).
				f.item("item/completed", map[string]any{"type": "agentMessage", "id": "answer", "text": "approval: " + string(msg.Result)})
				f.complete("completed", "")
				continue
			}
			reply(map[string]any{})
		}
	}
}

func (f *fakeServer) play(text string) {
	switch {
	case strings.HasPrefix(text, "usage-"):
		// The first and replayed snapshot are the reported incident.
		snapshot := func(n int64) {
			f.usage(130170819+194213*n, 204020+220*n, 194213, 220, 129273880+193523*n, 193523)
		}
		status := "completed"
		switch text {
		case "usage-first":
			snapshot(0)
		case "usage-replayed":
			snapshot(0)
			status = "interrupted"
		case "usage-replay-growth", "usage-replay-completed":
			snapshot(0)
			snapshot(1)
			if text == "usage-replay-growth" {
				status = "interrupted"
			}
		case "usage-next":
			snapshot(1)
		case "usage-interrupt":
			snapshot(2)
			status = "interrupted"
		case "usage-regress":
			snapshot(0)
		case "usage-out-of-order":
			snapshot(3)
			snapshot(3)
			snapshot(1)
		case "usage-malformed":
			f.notify("thread/tokenUsage/updated", map[string]any{"turnId": f.turn, "tokenUsage": map[string]any{"total": map[string]any{}}})
		}
		f.complete(status, "")
	case strings.Contains(text, "sections"):
		f.item("item/started", map[string]any{"type": "reasoning", "id": "r1", "summary": []string{}, "content": []string{}})
		f.notify("item/reasoning/summaryPartAdded", map[string]any{"turnId": f.turn, "itemId": "r1", "summaryIndex": 0})
		f.notify("item/reasoning/summaryTextDelta", map[string]any{"turnId": f.turn, "itemId": "r1", "summaryIndex": 0, "delta": "**Reading files**\n\nlisted it."})
		f.notify("item/reasoning/summaryPartAdded", map[string]any{"turnId": f.turn, "itemId": "r1", "summaryIndex": 1})
		f.notify("item/reasoning/summaryTextDelta", map[string]any{"turnId": f.turn, "itemId": "r1", "summaryIndex": 1, "delta": "**Answering**\n\ndone."})
		f.item("item/completed", map[string]any{"type": "reasoning", "id": "r1", "summary": []string{"**Reading files**\n\nlisted it.", "**Answering**\n\ndone."}, "content": []string{}})
		f.item("item/completed", map[string]any{"type": "reasoning", "id": "r2", "summary": []string{"**Late**", "body"}, "content": []string{}})
		f.complete("completed", "")
	case strings.Contains(text, "hello"):
		f.notify("warning", map[string]any{"message": "Model metadata for `fake-model` not found."})
		f.notify("error", map[string]any{"turnId": f.turn, "willRetry": true, "error": map[string]any{"message": "Reconnecting... 1/5"}})
		f.item("item/started", map[string]any{"type": "agentMessage", "id": "m1", "text": ""})
		f.notify("item/agentMessage/delta", map[string]any{"turnId": f.turn, "itemId": "m1", "delta": "Hel"})
		f.notify("item/agentMessage/delta", map[string]any{"turnId": f.turn, "itemId": "m1", "delta": "lo"})
		f.item("item/completed", map[string]any{"type": "agentMessage", "id": "m1", "text": "Hello"})
		f.item("item/completed", map[string]any{"type": "reasoning", "id": "r1", "summary": []string{"thinking"}, "content": []string{}})
		f.item("item/started", map[string]any{"type": "commandExecution", "id": "c1", "command": "ls", "status": "inProgress"})
		f.item("item/completed", map[string]any{"type": "commandExecution", "id": "c1", "command": "ls", "status": "completed", "aggregatedOutput": "a.txt\n"})
		f.item("item/started", map[string]any{"type": "mcpToolCall", "id": "t1", "server": "store", "tool": "get", "arguments": map[string]any{"k": 1}, "status": "inProgress"})
		f.item("item/completed", map[string]any{"type": "mcpToolCall", "id": "t1", "server": "store", "tool": "get", "status": "failed",
			"result": map[string]any{"content": []any{map[string]any{"type": "text", "text": "tool says no"}}}})
		f.item("item/completed", map[string]any{"type": "fileChange", "id": "f1", "status": "completed", "changes": []any{map[string]any{"path": "a.txt", "kind": "add"}}})
		f.item("item/completed", map[string]any{"type": "webSearch", "id": "w1", "query": "grasp"})
		f.notify("turn/plan/updated", map[string]any{"turnId": f.turn, "plan": []any{
			map[string]any{"step": "read", "status": "completed"}, map[string]any{"step": "write", "status": "inProgress"}}})
		f.notify("item/agentMessage/delta", map[string]any{"turnId": "stale-turn", "itemId": "x", "delta": "stale"})
		// Each hello consumes the same two requests and advances the
		// running thread counters.
		n := f.helloCount
		f.usage(1100+200*n, 40+60*n, 100, 40, 30*n, 0)
		f.usage(1200+200*n, 60+60*n, 100, 20, 30+30*n, 30)
		f.helloCount++
		f.complete("completed", "")
	case strings.Contains(text, "fail"):
		f.notify("error", map[string]any{"turnId": f.turn, "willRetry": false, "error": map[string]any{"message": "provider exploded"}})
		f.complete("failed", "")
	case strings.Contains(text, "auth"):
		f.complete("failed", "401 Unauthorized: https://api.openai.com/v1/responses")
	case strings.Contains(text, "ask"):
		f.send(map[string]any{"id": 99, "method": "item/commandExecution/requestApproval", "params": map[string]any{"threadId": f.thread, "turnId": f.turn}})
	case strings.Contains(text, "elicit"):
		f.send(map[string]any{"id": 98, "method": "mcpServer/elicitation/request", "params": map[string]any{}})
	case strings.Contains(text, "legacy"):
		f.send(map[string]any{"id": 97, "method": "execCommandApproval", "params": map[string]any{}})
	case strings.Contains(text, "unknown-request"):
		f.send(map[string]any{"id": 96, "method": "item/tool/requestUserInput", "params": map[string]any{}})
		f.complete("completed", "")
	case text == "parallel children":
		f.notify("thread/started", map[string]any{"thread": map[string]any{
			"id": "queue", "parentThreadId": f.thread, "path": filepath.Join(os.Getenv("CODEX_HOME"), "sessions", "queue.jsonl"),
		}})
		for _, id := range []string{"a-slow", "prs", "queue"} {
			for _, kind := range []string{"started", "interacted", "completed"} {
				f.item("item/completed", map[string]any{"type": "subAgentActivity", "id": id + kind, "kind": kind,
					"agentThreadId": id, "agentPath": "/root/" + id, "model": "child-model", "reasoningEffort": "medium"})
			}
		}
		for _, turn := range []string{"stale", "prs-turn", "prs-turn"} {
			u := map[string]any{"inputTokens": 128, "outputTokens": 32, "cachedInputTokens": 24}
			f.notify("thread/tokenUsage/updated", map[string]any{"threadId": "prs", "turnId": turn,
				"tokenUsage": map[string]any{"total": u, "last": u}})
		}
		f.notify("thread/tokenUsage/updated", map[string]any{"threadId": "queue", "turnId": "queue-turn",
			"tokenUsage": map[string]any{
				"total": map[string]any{"inputTokens": 250, "outputTokens": 50},
				"last":  map[string]any{"inputTokens": 150, "outputTokens": 30},
			}})
		f.complete("completed", "")
	case strings.Contains(text, "delegate"):
		kind, child := "started", "child-1"
		if strings.Contains(text, "followup") {
			kind = "interacted"
		}
		if strings.Contains(text, "gone") {
			child = "gone-1"
		}
		f.item("item/completed", map[string]any{"type": "subAgentActivity", "id": "call_1", "kind": kind,
			"agentThreadId": child, "agentPath": "/root/helper"})
		if strings.Contains(text, "reused") {
			for i, activity := range []string{"completed", "interacted", "completed"} {
				f.item("item/completed", map[string]any{"type": "subAgentActivity", "id": fmt.Sprintf("step-%d", i), "kind": activity,
					"agentThreadId": child, "agentPath": "/root/helper"})
			}
		}
		f.complete("completed", "")
	case strings.Contains(text, "spawn"):
		f.childStubborn = strings.Contains(text, "stubborn")
		spawn := map[string]any{"type": "collabAgentToolCall", "id": "s1", "tool": "spawnAgent", "senderThreadId": f.thread,
			"receiverThreadIds": []string{"child-1"}, "status": "completed", "agentsStates": map[string]any{"child-1": map[string]any{"status": "pendingInit"}}}
		f.item("item/completed", spawn)
		f.item("item/completed", map[string]any{"type": "collabAgentToolCall", "id": "s2", "tool": "spawnAgent", "senderThreadId": f.thread,
			"receiverThreadIds": []string{"child-2"}, "status": "completed", "agentsStates": map[string]any{"child-2": map[string]any{"status": "completed"}}})
		f.notify("turn/completed", map[string]any{"threadId": "child-0", "turn": map[string]any{"id": "child-turn", "status": "completed"}})
		if strings.Contains(text, "broken") {
			f.complete("failed", "parent turn broke")
			return
		}
		f.complete("completed", "")
	case strings.Contains(text, "die"):
		os.Exit(3)
	case strings.Contains(text, "hang"):
		f.mode = "hang"
	default: // "wait": stays open until steered or interrupted
		f.mode = "wait"
	}
}

// installFake puts a `codex` wrapper for the fake on PATH. It returns the file
// the fake writes its argv to.
func installFake(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nexec \"" + os.Args[0] + "\" -test.run=^TestFakeAppServer$ -- \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	argsFile := filepath.Join(dir, "argv")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GRASP_FAKE_CODEX", "1")
	t.Setenv("GRASP_FAKE_CODEX_ARGS", argsFile)
	t.Setenv("GRASP_MODEL_CONNECTION", "")
	return argsFile
}
