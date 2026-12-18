package cursorsdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"backend/internal/provider"
)

type recorder struct {
	mu     sync.Mutex
	frames []map[string]any
}

func (r *recorder) add(raw json.RawMessage) {
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	r.mu.Lock()
	r.frames = append(r.frames, m)
	r.mu.Unlock()
}

func (r *recorder) snapshot() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]map[string]any(nil), r.frames...)
}

func (r *recorder) updates(kind string) []map[string]any {
	var out []map[string]any
	for _, f := range r.snapshot() {
		if u, ok := f["update"].(map[string]any); ok && u["sessionUpdate"] == kind {
			out = append(out, u)
		}
	}
	return out
}

func (r *recorder) text(kind string) string {
	var sb strings.Builder
	for _, u := range r.updates(kind) {
		sb.WriteString(u["content"].(map[string]any)["text"].(string))
	}
	return sb.String()
}

func (r *recorder) ofType(typ string) []map[string]any {
	var out []map[string]any
	for _, f := range r.snapshot() {
		if f["type"] == typ {
			out = append(out, f)
		}
	}
	return out
}

// installFake points the provider at the fake bridge and an SDK directory
// that passes the install check.
func installFake(t *testing.T) Config {
	t.Helper()
	dir := t.TempDir()
	node := filepath.Join(dir, "node")
	script := "#!/bin/sh\nexec \"$GRASP_FAKE_CURSOR_BIN\" -test.run=^TestFakeBridge$\n"
	if err := os.WriteFile(node, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	sdk := filepath.Join(dir, "sdk")
	if err := os.MkdirAll(filepath.Join(sdk, "node_modules", "@cursor", "sdk"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdk, "node_modules", "@cursor", "sdk", "package.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	models, _ := filepath.Abs("testdata/models.json")
	t.Setenv("GRASP_FAKE_CURSOR_BRIDGE", "1")
	t.Setenv("GRASP_FAKE_CURSOR_BIN", os.Args[0])
	t.Setenv("GRASP_FAKE_CURSOR_MODELS", models)
	t.Setenv("GRASP_CURSOR_SDK_DIR", "")
	t.Setenv("CURSOR_API_KEY", "key-test")
	t.Setenv("CONFIG_ROOT", "")
	return Config{Node: node, SDKDir: sdk, Runtime: "cursor-sdk"}
}

func open(t *testing.T, c Config, opts provider.OpenOptions) (*session, *recorder) {
	t.Helper()
	if opts.Cwd == "" {
		opts.Cwd = t.TempDir()
	}
	rec := &recorder{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sess, err := New(c).Open(context.Background(), ctx, opts, rec.add, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess.(*session), rec
}

func turnCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPromptStreamsTheTurnAndItsUsage(t *testing.T) {
	s, rec := open(t, installFake(t), provider.OpenOptions{Model: "gpt-5.5", ReasoningEffort: "xhigh"})
	if s.SessionID() != "agent-new" || s.Info().ModelID != "gpt-5.5" || !strings.Contains(s.Info().ModelName, "reasoning=extra-high") {
		t.Fatalf("session %q info %+v", s.SessionID(), s.Info())
	}
	res, err := s.Prompt(turnCtx(t), "hi", nil)
	if err != nil || res.StopReason != "end_turn" {
		t.Fatalf("res %+v err %v", res, err)
	}
	want := provider.TokenUsage{InputTokens: 25, OutputTokens: 10, CacheReadTokens: 60, CacheWriteTokens: 15}
	if res.Usage["gpt-5.5"] != want || res.UsagePartial {
		t.Fatalf("usage %+v", res)
	}
	if got := s.CumulativeUsage()["gpt-5.5"]; got != want {
		t.Fatalf("cumulative %+v", got)
	}
	if rec.text("agent_message_chunk") != "echo:hi" || rec.text("agent_thought_chunk") != "hmm" {
		t.Fatalf("frames %v", rec.snapshot())
	}
	call := rec.updates("tool_call")
	if len(call) != 1 || call[0]["title"] != "ask_question" || call[0]["rawInput"].(map[string]any)["q"] != float64(1) {
		t.Fatalf("tool_call %v", call)
	}
	done := rec.updates("tool_call_update")
	if len(done) != 1 || done[0]["status"] != "failed" || !strings.Contains(done[0]["content"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string), "answered") {
		t.Fatalf("tool_call_update %v", done)
	}
	if pd := rec.ofType("prompt_done"); len(pd) != 1 || pd[0]["stopReason"] != "end_turn" {
		t.Fatalf("prompt_done %v", pd)
	}
}

func TestResumeOpensTheSameAgent(t *testing.T) {
	s, _ := open(t, installFake(t), provider.OpenOptions{ResumeSessionID: "agent-old"})
	if s.SessionID() != "agent-old" || s.Info().ModelID != "default" {
		t.Fatalf("session %q model %q", s.SessionID(), s.Info().ModelID)
	}
}

// A resume Cursor cannot honor opens a new agent; the new session id is how
// the bridge learns the dialogue is gone and restores it.
func TestResumeOfAMissingAgentOpensANewOne(t *testing.T) {
	s, _ := open(t, installFake(t), provider.OpenOptions{ResumeSessionID: "agent-gone"})
	if s.SessionID() != "agent-new" {
		t.Fatalf("session %q", s.SessionID())
	}
}

func TestOpenRejectsAConfigRootTheSDKDoesNotRead(t *testing.T) {
	c := installFake(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CONFIG_ROOT", "/opt/cursor-config")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := New(c).Open(context.Background(), ctx, provider.OpenOptions{Cwd: t.TempDir()}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "CONFIG_ROOT=/opt/cursor-config") {
		t.Fatalf("err %v", err)
	}
	t.Setenv("CONFIG_ROOT", filepath.Join(home, ".cursor")+"/")
	s, _ := open(t, c, provider.OpenOptions{})
	if got := s.ConfigFiles(); len(got) != 2 || got[0] != filepath.Join(home, ".cursor", "mcp.json") {
		t.Fatalf("config files %v", got)
	}
	if l, ok := any(s).(provider.StartupToolLoader); !ok || !l.LoadsToolsAtStart() {
		t.Fatal("the SDK agent keeps the tools it loaded at open; the bridge must know")
	}
}

func TestOpenRejectsAnUnofferedModel(t *testing.T) {
	c := installFake(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := New(c).Open(context.Background(), ctx, provider.OpenOptions{Cwd: t.TempDir(), Model: "gpt-4"}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "不提供模型") {
		t.Fatalf("err %v", err)
	}
}

func TestSteerReachesTheRunningTurn(t *testing.T) {
	s, rec := open(t, installFake(t), provider.OpenOptions{})
	if err := s.Steer("early"); !errors.Is(err, provider.ErrNoActiveTurn) {
		t.Fatalf("idle steer: %v", err)
	}
	type result struct {
		res provider.TurnResult
		err error
	}
	out := make(chan result, 1)
	go func() {
		res, err := s.Prompt(turnCtx(t), "hang", nil)
		out <- result{res, err}
	}()
	waitFor(t, func() bool { return len(rec.updates("tool_call")) == 1 })
	if err := s.Steer("please decline"); !errors.Is(err, provider.ErrSteerDeclined) {
		t.Fatalf("declined steer: %v", err)
	}
	if err := s.Steer("go on"); err != nil {
		t.Fatal(err)
	}
	r := <-out
	if r.err != nil || r.res.StopReason != "end_turn" || !strings.Contains(rec.text("agent_message_chunk"), "steered:go on") {
		t.Fatalf("res %+v err %v frames %v", r.res, r.err, rec.snapshot())
	}
}

// Cursor moves a running tool call to the background when input arrives and
// the model drops its result, so a steer waits for the call to finish.
func TestSteerWaitsForTheRunningToolCall(t *testing.T) {
	s, rec := open(t, installFake(t), provider.OpenOptions{})
	out := make(chan error, 1)
	go func() {
		_, err := s.Prompt(turnCtx(t), "in tool", nil)
		out <- err
	}()
	waitFor(t, func() bool { return len(rec.updates("tool_call")) == 1 })
	if err := s.Steer("go on"); err != nil {
		t.Fatal(err)
	}
	if err := <-out; err != nil {
		t.Fatal(err)
	}
	if got := rec.text("agent_message_chunk"); got != "steered:go on" {
		t.Fatalf("reply %q", got)
	}
	if u := rec.updates("tool_call_update"); len(u) != 1 || u[0]["status"] != "completed" {
		t.Fatalf("tool %v", u)
	}
}

// A run that ends inside a tool call hands back the input that waited for it,
// and closes the tool it left open.
func TestSteerDuringAToolTheRunEndsInIsHandedBack(t *testing.T) {
	s, rec := open(t, installFake(t), provider.OpenOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	turn := make(chan error, 1)
	go func() {
		_, err := s.Prompt(ctx, "in tool forever", nil)
		turn <- err
	}()
	waitFor(t, func() bool { return len(rec.updates("tool_call")) == 1 })
	steer := make(chan error, 1)
	go func() { steer <- s.Steer("go on") }()
	select {
	case err := <-steer:
		t.Fatalf("steer answered while the tool was running: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	if err := <-turn; !errors.Is(err, context.Canceled) {
		t.Fatalf("turn: %v", err)
	}
	select {
	case err := <-steer:
		if !errors.Is(err, provider.ErrSteerDeclined) {
			t.Fatalf("steer: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("steer still waiting after the run ended")
	}
	if strings.Contains(rec.text("agent_message_chunk"), "backgrounded") {
		t.Fatalf("the steer reached Cursor during the tool call: %v", rec.snapshot())
	}
	if u := rec.updates("tool_call_update"); len(u) != 1 || u[0]["toolCallId"] != "c1" || u[0]["status"] != "failed" {
		t.Fatalf("open tool %v", u)
	}
}

// A steer waits as long as the run does: Cursor takes input at the run's next
// step, which may be behind a long tool call. Input the run ends without is
// handed back, and an answer that never comes is given up on once the run
// has ended.
func TestSteerWaitsForTheRunToTakeOrHandBackInput(t *testing.T) {
	old := steerSettle
	steerSettle = 50 * time.Millisecond
	t.Cleanup(func() { steerSettle = old })
	s, rec := open(t, installFake(t), provider.OpenOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	turn := make(chan error, 1)
	go func() {
		_, err := s.Prompt(ctx, "hang", nil)
		turn <- err
	}()
	waitFor(t, func() bool { return len(rec.updates("tool_call")) == 1 })
	steers := make(chan error, 2)
	for _, text := range []string{"please wait", "silent"} {
		go func() { steers <- s.Steer(text) }()
	}
	select {
	case err := <-steers:
		t.Fatalf("steer answered while the run was still busy: %v", err)
	case <-time.After(3 * steerSettle):
	}
	cancel()
	if err := <-turn; !errors.Is(err, context.Canceled) {
		t.Fatalf("turn: %v", err)
	}
	for range 2 {
		select {
		case err := <-steers:
			if !errors.Is(err, provider.ErrSteerDeclined) {
				t.Fatalf("steer after the run ended: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("steer still waiting after the run ended")
		}
	}
}

func TestCancelBeforeCursorSavedTheRunReplaysIt(t *testing.T) {
	s, rec := open(t, installFake(t), provider.OpenOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan error, 1)
	var res provider.TurnResult
	go func() {
		var err error
		res, err = s.Prompt(ctx, "hang", nil)
		out <- err
	}()
	waitFor(t, func() bool { return len(rec.updates("tool_call")) == 1 })
	cancel()
	if err := <-out; !errors.Is(err, context.Canceled) || res.StopReason != "cancelled" {
		t.Fatalf("res %+v err %v", res, err)
	}
	// Usage of the model call that completed before the cancel is kept.
	if u := res.Usage["default"]; u.InputTokens != 30 || u.CacheReadTokens != 20 || !res.UsagePartial {
		t.Fatalf("partial usage %+v", res)
	}
	if _, err := s.Prompt(turnCtx(t), "next", nil); err != nil {
		t.Fatal(err)
	}
	got := rec.text("agent_message_chunk")
	if !strings.Contains(got, "hang") || !strings.HasSuffix(got, "New message:\n\nnext") {
		t.Fatalf("replay %q", got)
	}
	// Only once.
	if _, err := s.Prompt(turnCtx(t), "third", nil); err != nil {
		t.Fatal(err)
	}
	if got := rec.text("agent_message_chunk"); !strings.HasSuffix(got, "echo:third") {
		t.Fatalf("third %q", got)
	}
}

func TestReplayDroppedAgainIsReplayedAgain(t *testing.T) {
	s, rec := open(t, installFake(t), provider.OpenOptions{})
	cancelled := func(text string) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		out := make(chan error, 1)
		calls := len(rec.updates("tool_call"))
		go func() {
			_, err := s.Prompt(ctx, text, nil)
			out <- err
		}()
		waitFor(t, func() bool { return len(rec.updates("tool_call")) == calls+1 })
		cancel()
		if err := <-out; !errors.Is(err, context.Canceled) {
			t.Fatalf("%s: %v", text, err)
		}
	}
	cancelled("first hang")
	cancelled("second hang")
	if _, err := s.Prompt(turnCtx(t), "next", nil); err != nil {
		t.Fatal(err)
	}
	got := rec.text("agent_message_chunk")
	if !strings.Contains(got, "first hang\n\nsecond hang\n\nNew message:\n\nnext") {
		t.Fatalf("replay %q", got)
	}
}

func TestStopBeforeSendReply(t *testing.T) {
	old := provider.InterruptGrace
	provider.InterruptGrace = 100 * time.Millisecond
	t.Cleanup(func() { provider.InterruptGrace = old })
	const replay = "slow start\n\nNew message:\n\nnext"
	for _, tc := range []struct {
		name, prompt, wantSuffix string
		useCancel, wantExit      bool
	}{
		{name: "context", prompt: "slow start", wantSuffix: replay},
		{name: "Cancel", prompt: "slow start", wantSuffix: replay, useCancel: true},
		{name: "send rejected", prompt: "slow start rejected", wantSuffix: "slow start rejected\n\nNew message:\n\nnext"},
		{name: "SDK unresponsive", prompt: "slow start hangs", useCancel: true, wantExit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantExit {
				old := startGrace
				startGrace = 100 * time.Millisecond
				t.Cleanup(func() { startGrace = old })
			}
			s, rec := open(t, installFake(t), provider.OpenOptions{})
			var logs bytes.Buffer
			if tc.name == "send rejected" {
				writer := log.Writer()
				log.SetOutput(&logs)
				t.Cleanup(func() { log.SetOutput(writer) })
			}
			ctx, cancel := context.WithCancel(turnCtx(t))
			defer cancel()
			stopped := make(chan error, 1)
			go func() {
				_, err := s.Prompt(ctx, tc.prompt, nil)
				stopped <- err
			}()
			waitFor(t, func() bool { return rec.text("agent_thought_chunk") == "starting" })
			if tc.useCancel {
				if err := s.Cancel(); err != nil {
					t.Fatal(err)
				}
			} else {
				cancel()
			}
			if !tc.wantExit {
				// A slow SDK start may outlast the entire interrupt grace.
				select {
				case err := <-stopped:
					t.Fatalf("prompt ended before the send reply: %v", err)
				case <-time.After(2 * provider.InterruptGrace):
				}
				if _, err := s.proc.call(turnCtx(t), map[string]any{"type": "release_start"}); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err := <-stopped:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("stopped prompt: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("prompt did not stop")
			}
			if tc.wantExit {
				select {
				case <-s.Done():
				default:
					t.Fatal("prompt returned with the unresponsive bridge still alive")
				}
				return
			}
			res, err := s.Prompt(turnCtx(t), "next", nil)
			if err != nil || res.StopReason != "end_turn" {
				t.Fatalf("next prompt: %+v, %v", res, err)
			}
			if got := rec.text("agent_message_chunk"); !strings.HasSuffix(got, tc.wantSuffix) {
				t.Fatalf("next message: %q", got)
			}
			if tc.name == "send rejected" {
				if got := logs.String(); !strings.Contains(got, "send rejected for [redacted]") || strings.Contains(got, "key-test") {
					t.Fatalf("send rejection diagnostic: %q", got)
				}
				if _, err := s.Prompt(turnCtx(t), "third", nil); err != nil || !strings.HasSuffix(rec.text("agent_message_chunk"), "echo:third") {
					t.Fatalf("rejected input replayed more than once: %v", err)
				}
			}
		})
	}
}

func TestFailedRunEndsTheTurnFailed(t *testing.T) {
	s, rec := open(t, installFake(t), provider.OpenOptions{})
	res, err := s.Prompt(turnCtx(t), "fail", nil)
	if err == nil || res.StopReason != "failed" || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("res %+v err %v", res, err)
	}
	if e := rec.ofType("error_text"); len(e) != 1 {
		t.Fatalf("error_text %v", rec.snapshot())
	}
}

func TestCloseStopsTheBridge(t *testing.T) {
	s, _ := open(t, installFake(t), provider.OpenOptions{})
	// Hold close on the pipe after it has chosen the idle shutdown budget.
	// A racing Prompt must not start a run needing the longer startup budget.
	t.Run("rejects new turns during close", func(t *testing.T) {
		s.proc.writeMu.Lock()
		defer s.proc.writeMu.Unlock()
		go func() { _ = s.Close() }()
		waitFor(t, func() bool {
			s.proc.mu.Lock()
			defer s.proc.mu.Unlock()
			return len(s.proc.pending) > 0
		})
		rejected := make(chan error, 1)
		ctx := turnCtx(t)
		go func() {
			_, err := s.Prompt(ctx, "new turn", nil)
			rejected <- err
		}()
		select {
		case err := <-rejected:
			if err == nil {
				t.Fatal("started a new turn during close")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("prompt waited on a closing bridge")
		}
	})
	_ = s.Close()
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("bridge still running")
	}
}

func TestCloseWaitsForStartingRun(t *testing.T) {
	s, rec := open(t, installFake(t), provider.OpenOptions{})
	old := closeGrace
	closeGrace = 50 * time.Millisecond
	t.Cleanup(func() { closeGrace = old })
	ctx := turnCtx(t)
	stopped := make(chan error, 1)
	go func() {
		_, err := s.Prompt(ctx, "slow start close", nil)
		stopped <- err
	}()
	waitFor(t, func() bool { return rec.text("agent_thought_chunk") == "starting" })
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; !errors.Is(err, context.Canceled) {
		t.Fatalf("starting run did not finish cancelling before close: %v", err)
	}
}
