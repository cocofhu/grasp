package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"backend/internal/i18n"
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

func (r *recorder) reset() {
	r.mu.Lock()
	r.frames = nil
	r.mu.Unlock()
}

// updates returns the session_update payloads of one kind.
func (r *recorder) updates(kind string) []map[string]any {
	var out []map[string]any
	for _, f := range r.snapshot() {
		if u, ok := f["update"].(map[string]any); ok && u["sessionUpdate"] == kind {
			out = append(out, u)
		}
	}
	return out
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

func (r *recorder) text(kind string) string {
	var sb strings.Builder
	for _, u := range r.updates(kind) {
		sb.WriteString(u["content"].(map[string]any)["text"].(string))
	}
	return sb.String()
}

func open(t *testing.T, opts provider.OpenOptions) (*session, *recorder) {
	t.Helper()
	installFake(t)
	if opts.Cwd == "" {
		opts.Cwd = t.TempDir()
	}
	rec := &recorder{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sess, err := New().Open(context.Background(), ctx, opts, rec.add, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess.(*session), rec
}

func prompt(t *testing.T, s *session, ctx context.Context, text string) (provider.TurnResult, error) {
	t.Helper()
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
	}
	return s.Prompt(ctx, text, nil)
}

// startTurn runs Prompt in the background and returns once the turn is live.
func startTurn(t *testing.T, s *session, ctx context.Context, text string) <-chan provider.TurnResult {
	t.Helper()
	type outcome = provider.TurnResult
	done := make(chan outcome, 1)
	errs := make(chan error, 1)
	go func() {
		res, err := s.Prompt(ctx, text, nil)
		errs <- err
		done <- res
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		live := s.turn != nil && s.turn.id != ""
		s.mu.Unlock()
		if live {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("turn never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	out := make(chan provider.TurnResult, 1)
	go func() {
		err := <-errs
		res := <-done
		res.StopReason += "|" + errString(err)
		out <- res
	}()
	return out
}

func errString(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	return err.Error()
}

func await(t *testing.T, ch <-chan provider.TurnResult) provider.TurnResult {
	t.Helper()
	select {
	case res := <-ch:
		return res
	case <-time.After(10 * time.Second):
		t.Fatal("turn did not finish")
	}
	return provider.TurnResult{}
}

func TestReasoningSummaryPartsKeepTheirHeadlines(t *testing.T) {
	s, rec := open(t, provider.OpenOptions{})
	if _, err := prompt(t, s, nil, "sections"); err != nil {
		t.Fatal(err)
	}
	want := "**Reading files**\n\nlisted it.\n\n**Answering**\n\ndone.**Late**\n\nbody"
	if got := rec.text("agent_thought_chunk"); got != want {
		t.Fatalf("reasoning = %q, want %q", got, want)
	}
}

func TestTurnStartReplaysNotificationsInOrder(t *testing.T) {
	turn := &activeTurn{pending: []notification{}, streamed: map[string]bool{}}
	s := &session{turn: turn}
	var rec recorder
	receive := func(text string) {
		t.Helper()
		frame := fmt.Sprintf(`{"method":"item/agentMessage/delta","params":{"turnId":"current","itemId":"a","delta":%q}}`, text)
		if err := s.onNotification(json.RawMessage(frame)); err != nil {
			t.Fatal(err)
		}
	}
	first := true
	s.onEvent = func(raw json.RawMessage) {
		rec.add(raw)
		if first {
			first = false
			receive("3")
		}
	}
	receive("1")
	receive("2")
	s.bindTurn(turn, "current")
	receive("4")
	for _, update := range rec.updates("agent_message_chunk") {
		if update["messageId"] != "a" {
			t.Fatalf("missing delta identity: %v", update)
		}
	}
	if got := rec.text("agent_message_chunk"); got != "1234" {
		t.Fatalf("notification order = %q", got)
	}
}

func TestUnidentifiedTurnEndsTheAppServer(t *testing.T) {
	s, _ := open(t, provider.OpenOptions{})
	if _, err := prompt(t, s, nil, "missing-turn-id"); err == nil || !strings.Contains(err.Error(), i18n.T(i18n.CodexTurnFailed)) {
		t.Fatalf("missing turn ID: %v", err)
	}
	select {
	case <-s.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("unidentified turn left running")
	}
}

func TestResumeBindsOnlyTheRequestedTurn(t *testing.T) {
	for _, text := range []string{"resume-usage hello", "early-events"} {
		t.Run(text, func(t *testing.T) {
			opts := provider.OpenOptions{StateDir: t.TempDir(), ResumeSessionID: "thread-restored"}
			// Both requests after this checkpoint belong to the new turn.
			base := threadUsage{Total: &provider.TokenUsage{InputTokens: 1000}}
			if !provider.SaveUsageBaseline(opts.StateDir, "codex/"+opts.ResumeSessionID, &base) {
				t.Fatal("saving usage checkpoint")
			}
			s, rec := open(t, opts)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			res, err := prompt(t, s, ctx, text)
			if err != nil || res.StopReason != "end_turn" {
				t.Fatalf("resumed turn = %+v, err = %v", res, err)
			}
			if got := rec.text("agent_message_chunk"); got != "Hello" {
				t.Fatalf("resumed text = %q", got)
			}
			if done := rec.ofType("prompt_done"); len(done) != 1 {
				t.Fatalf("completions = %v", done)
			}
			want := provider.TokenUsage{InputTokens: 170, OutputTokens: 60, CacheReadTokens: 30}
			if res.UsagePartial || res.Usage["default"] != want || s.CumulativeUsage()["default"] != want {
				t.Fatalf("resumed usage = %+v, cumulative = %+v", res.Usage, s.CumulativeUsage())
			}
		})
	}
}

func TestPromptMapsItemsAndUsage(t *testing.T) {
	s, rec := open(t, provider.OpenOptions{})
	if s.SessionID() != "thread-new" || s.Info().ModelID != "fake-model" || !s.ReportsUsage() || !s.Capabilities().Steer || !s.Capabilities().Resume {
		t.Fatalf("session identity: id=%q info=%+v", s.SessionID(), s.Info())
	}
	if len(s.AgentPIDs()) != 1 || s.CWD() == "" || s.FSRoot() != s.CWD() {
		t.Fatalf("pids=%v cwd=%q fsroot=%q", s.AgentPIDs(), s.CWD(), s.FSRoot())
	}
	if s.CumulativeUsage() != nil {
		t.Fatal("usage before any turn")
	}
	res, err := prompt(t, s, nil, "hello")
	if err != nil || res.StopReason != "end_turn" || res.UsagePartial {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	want := provider.TokenUsage{InputTokens: 170, OutputTokens: 60, CacheReadTokens: 30}
	if res.Usage["default"] != want {
		t.Fatalf("turn usage = %+v, want %+v", res.Usage, want)
	}
	if got := rec.text("agent_message_chunk"); got != "Hello" {
		t.Fatalf("streamed message must not repeat on completion: %q", got)
	}
	if got := rec.text("agent_thought_chunk"); got != "thinking" {
		t.Fatalf("reasoning = %q", got)
	}
	calls := rec.updates("tool_call")
	if len(calls) != 2 || calls[0]["title"] != "ls" || calls[1]["title"] != "store/get" {
		t.Fatalf("tool calls = %v", calls)
	}
	if calls[0]["rawInput"].(map[string]any)["command"] != "ls" || calls[1]["rawInput"].(map[string]any)["k"] != float64(1) {
		t.Fatalf("tool inputs = %v", calls)
	}
	updates := rec.updates("tool_call_update")
	got := map[string]string{}
	for _, u := range updates {
		text := ""
		if c, ok := u["content"].([]any); ok {
			text = c[0].(map[string]any)["content"].(map[string]any)["text"].(string)
		}
		got[u["toolCallId"].(string)] = u["status"].(string) + ":" + text
	}
	for id, want := range map[string]string{"c1": "completed:a.txt\n", "t1": "failed:tool says no", "f1": "completed:a.txt", "w1": "completed:"} {
		if got[id] != want {
			t.Fatalf("tool %s = %q, want %q (all %v)", id, got[id], want, got)
		}
	}
	plans := rec.updates("plan")
	if len(plans) != 1 {
		t.Fatalf("plans = %v", plans)
	}
	entries := plans[0]["entries"].([]any)
	if entries[1].(map[string]any)["status"] != "in_progress" || entries[0].(map[string]any)["content"] != "read" {
		t.Fatalf("plan entries = %v", entries)
	}
	if len(rec.ofType("error_text")) != 0 {
		t.Fatal("warnings and retried errors must not surface as errors")
	}
	done := rec.ofType("prompt_done")
	if len(done) != 1 || done[0]["stopReason"] != "end_turn" || done[0]["usage"] == nil || done[0]["usagePartial"] != nil {
		t.Fatalf("prompt_done = %v", done)
	}
	if _, err := prompt(t, s, nil, "hello"); err != nil {
		t.Fatal(err)
	}
	if cum := s.CumulativeUsage()["default"]; cum.InputTokens != 340 || cum.OutputTokens != 120 || cum.CacheReadTokens != 60 {
		t.Fatalf("cumulative usage = %+v", cum)
	}
}

func TestSteerJoinsRunningTurn(t *testing.T) {
	s, rec := open(t, provider.OpenOptions{})
	if err := s.Steer("early"); !errors.Is(err, provider.ErrNoActiveTurn) {
		t.Fatalf("steer without a turn: %v", err)
	}
	ch := startTurn(t, s, context.Background(), "wait")
	if err := s.Steer("more detail"); err != nil {
		t.Fatal(err)
	}
	if res := await(t, ch); res.StopReason != "end_turn|" {
		t.Fatalf("steered turn = %+v", res)
	}
	if updates := rec.updates("agent_message_chunk"); len(updates) != 1 || updates[0]["messageId"] != "steered" {
		t.Fatalf("missing completed identity: %v", updates)
	}
	if got := rec.text("agent_message_chunk"); got != "steered: more detail" {
		t.Fatalf("steered output = %q", got)
	}
	if err := s.Steer("late"); !errors.Is(err, provider.ErrNoActiveTurn) {
		t.Fatalf("steer after the turn: %v", err)
	}
}

func TestSteerRaceWithTurnEndIsNoTurn(t *testing.T) {
	s, _ := open(t, provider.OpenOptions{})
	ch := startTurn(t, s, context.Background(), "wait")
	s.mu.Lock()
	turn := s.turn
	s.mu.Unlock()
	if err := s.Steer("x"); err != nil {
		t.Fatal(err)
	}
	await(t, ch)
	// The turn ended between the check and turn/steer: the fake rejects it.
	s.mu.Lock()
	s.turn = turn
	s.mu.Unlock()
	go func() {
		time.Sleep(20 * time.Millisecond)
		s.mu.Lock()
		s.turn = nil
		s.mu.Unlock()
	}()
	if err := s.Steer("y"); !errors.Is(err, provider.ErrNoActiveTurn) {
		t.Fatalf("rejected steer on an ended turn: %v", err)
	}
}

func TestAnUnansweredSteerIsSettledByWhatTheTurnRecorded(t *testing.T) {
	old := steerTimeout
	steerTimeout = 100 * time.Millisecond
	t.Cleanup(func() { steerTimeout = old })
	for _, tc := range []struct {
		text string
		want error
	}{
		{"slowreceipt", nil},
		{"lostreceipt", provider.ErrNoActiveTurn},
	} {
		t.Run(tc.text, func(t *testing.T) {
			s, _ := open(t, provider.OpenOptions{})
			ch := startTurn(t, s, context.Background(), "wait")
			if err := s.Steer(tc.text); !errors.Is(err, tc.want) {
				t.Fatalf("steer = %v, want %v", err, tc.want)
			}
			await(t, ch)
		})
	}
}

func TestCancelInterruptsWithoutKillingProcess(t *testing.T) {
	s, rec := open(t, provider.OpenOptions{})
	if err := s.Cancel(); err != nil {
		t.Fatal(err)
	}
	ch := startTurn(t, s, context.Background(), "wait")
	if err := s.Cancel(); err != nil {
		t.Fatal(err)
	}
	if res := await(t, ch); res.StopReason != "cancelled|canceled" {
		t.Fatalf("cancelled turn = %+v", res)
	}
	if done := rec.ofType("prompt_done"); len(done) != 1 || done[0]["stopReason"] != "cancelled" {
		t.Fatalf("prompt_done = %v", done)
	}
	if res, err := prompt(t, s, nil, "hello"); err != nil || res.StopReason != "end_turn" {
		t.Fatalf("process must survive an interrupt: %+v %v", res, err)
	}
}

func TestContextCancelCauses(t *testing.T) {
	s, rec := open(t, provider.OpenOptions{})
	for _, tc := range []struct {
		cause      error
		stop       string
		promptDone bool
		errorText  bool
	}{
		{cause: provider.ErrTurnRecover, stop: "recover|turn recover"},
		{cause: provider.ErrTurnTimeout, stop: provider.TimeoutStopReason(provider.ErrTurnTimeout) + "|turn timeout", promptDone: true, errorText: true},
		{cause: provider.ErrTurnStuck, stop: provider.TimeoutStopReason(provider.ErrTurnStuck) + "|" + provider.ErrTurnStuck.Error(), promptDone: true, errorText: true},
		{cause: context.Canceled, stop: "cancelled|canceled", promptDone: true},
	} {
		rec.reset()
		ctx, cancel := context.WithCancelCause(context.Background())
		ch := startTurn(t, s, ctx, "wait")
		cancel(tc.cause)
		if res := await(t, ch); res.StopReason != tc.stop {
			t.Fatalf("cause %v: stop = %q, want %q", tc.cause, res.StopReason, tc.stop)
		}
		if got := len(rec.ofType("prompt_done")) == 1; got != tc.promptDone {
			t.Fatalf("cause %v: prompt_done emitted=%v", tc.cause, got)
		}
		if got := len(rec.ofType("error_text")) == 1; got != tc.errorText {
			t.Fatalf("cause %v: error_text emitted=%v", tc.cause, got)
		}
	}
}

func TestUnresponsiveInterruptStopsProcess(t *testing.T) {
	old := provider.InterruptGrace
	provider.InterruptGrace = 100 * time.Millisecond
	t.Cleanup(func() { provider.InterruptGrace = old })
	s, _ := open(t, provider.OpenOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	ch := startTurn(t, s, ctx, "hang")
	cancel()
	start := time.Now()
	if res := await(t, ch); res.StopReason != "cancelled|canceled" {
		t.Fatalf("hung turn = %+v", res)
	}
	if waited := time.Since(start); waited > 2*time.Second {
		t.Fatalf("an unanswered interrupt held the turn for %s", waited)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("hung app-server was not stopped")
	}
	if banner, _ := s.ExitInfo(); !strings.Contains(banner, "Codex app-server") {
		t.Fatalf("banner = %q", banner)
	}
}

func TestFailedTurnsReportDiagnostics(t *testing.T) {
	s, rec := open(t, provider.OpenOptions{})
	res, err := prompt(t, s, nil, "fail")
	if res.StopReason != "failed" || err == nil || err.Error() != "provider exploded" {
		t.Fatalf("failed turn = %+v %v", res, err)
	}
	if errs := rec.ofType("error_text"); len(errs) != 1 || errs[0]["text"] != "provider exploded" {
		t.Fatalf("error_text = %v", errs)
	}
	if _, err := prompt(t, s, nil, "auth"); err == nil || err.Error() != i18n.T(i18n.CodexLoginRepaste) {
		t.Fatalf("auth failure = %v", err)
	}
	t.Setenv("GRASP_MODEL_CONNECTION", `{"x":1}`)
	if _, err := prompt(t, s, nil, "auth"); err == nil || !strings.Contains(err.Error(), "could not authenticate with the model connection") {
		t.Fatalf("connection auth failure = %v", err)
	}
}

func TestServerRequestsAreDeclined(t *testing.T) {
	s, rec := open(t, provider.OpenOptions{})
	for prompt_, want := range map[string]string{
		"ask":    `"decision":"decline"`,
		"legacy": `"decision":"denied"`,
		"elicit": `"action":"decline"`,
	} {
		rec.reset()
		if res, err := prompt(t, s, nil, prompt_); err != nil || res.StopReason != "end_turn" {
			t.Fatalf("%s: %+v %v", prompt_, res, err)
		}
		if got := rec.text("agent_message_chunk"); !strings.Contains(got, want) {
			t.Fatalf("%s: answer %q, want %s", prompt_, got, want)
		}
	}
	if res, err := prompt(t, s, nil, "unknown-request"); err != nil || res.StopReason != "end_turn" {
		t.Fatalf("unknown request: %+v %v", res, err)
	}
}

func TestProcessExitDuringTurn(t *testing.T) {
	s, rec := open(t, provider.OpenOptions{})
	res, err := prompt(t, s, nil, "die")
	if res.StopReason != "failed" || err == nil {
		t.Fatalf("exit during turn = %+v %v", res, err)
	}
	if len(rec.ofType("error_text")) != 1 {
		t.Fatal("exit must be reported")
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed")
	}
	if banner, waitErr := s.ExitInfo(); waitErr == nil || !strings.Contains(banner, "Exit code 3") {
		t.Fatalf("banner = %q err=%v", banner, waitErr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if res, err := s.Prompt(ctx, "hello", nil); res.StopReason != "cancelled" || !errors.Is(err, context.Canceled) {
		t.Fatalf("prompt on a cancelled ctx = %+v %v", res, err)
	}
}

func TestAttachmentsBecomeFileReferences(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	s, _ := open(t, provider.OpenOptions{})
	res, err := s.Prompt(context.Background(), "hello", []provider.PromptImage{{MimeType: "image/png", Data: "aGk="}})
	if err != nil || res.StopReason != "end_turn" {
		t.Fatalf("prompt with image = %+v %v", res, err)
	}
	if res, err := s.Prompt(context.Background(), "hello", []provider.PromptImage{{MimeType: "image/png", Data: "%%%"}}); err == nil || res.StopReason != "failed" {
		t.Fatalf("undecodable attachment = %+v %v", res, err)
	}
}

func TestResumeUsesExistingThread(t *testing.T) {
	s, _ := open(t, provider.OpenOptions{ResumeSessionID: "thread-old", Model: "gpt-x", FSRoot: "/fs"})
	if s.SessionID() != "thread-old" || s.FSRoot() != "/fs" {
		t.Fatalf("resumed id = %q fsroot=%q", s.SessionID(), s.FSRoot())
	}
	if res, err := prompt(t, s, nil, "hello"); err != nil || res.StopReason != "end_turn" {
		t.Fatalf("resumed turn = %+v %v", res, err)
	}
}

func TestResumeLongThreadWithoutLoadingTurns(t *testing.T) {
	s, rec := open(t, provider.OpenOptions{ResumeSessionID: "thread-long"})
	if s.SessionID() != "thread-long" || s.Info().ModelID != "fake-model" {
		t.Fatalf("resumed thread = %q, model = %q", s.SessionID(), s.Info().ModelID)
	}
	if res, err := prompt(t, s, nil, "hello"); err != nil || res.StopReason != "end_turn" {
		t.Fatalf("turn after resume = %+v, err = %v", res, err)
	}
	if got := rec.text("agent_message_chunk"); got != "Hello" {
		t.Fatalf("reply after resume = %q, want Hello", got)
	}
}

// A resumed thread runs with this process's model, reasoning effort and speed
// instead of the ones it was recorded with.
func TestResumeAppliesTheProcessSettings(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts provider.OpenOptions
		want string
	}{
		{"selected model", provider.OpenOptions{Model: "gpt-x"}, "gpt-x default"},
		{"configured model", provider.OpenOptions{CustomArgs: []string{"-c", `model="cfg-model"`}}, "cfg-model default"},
		{"catalog default", provider.OpenOptions{}, "fake-default default"},
		{"fast tier", provider.OpenOptions{Model: "gpt-x", ServiceTier: "fast"}, "gpt-x fast"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := filepath.Join(t.TempDir(), "model")
			t.Setenv("GRASP_FAKE_CODEX_RESUME_MODEL", record)
			tc.opts.ResumeSessionID = "thread-old"
			open(t, tc.opts)
			if got, _ := os.ReadFile(record); string(got) != tc.want {
				t.Fatalf("thread/resume model and tier = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResumeOfAMissingThreadStartsFresh(t *testing.T) {
	s, _ := open(t, provider.OpenOptions{ResumeSessionID: "thread-gone"})
	if s.SessionID() != "thread-new" {
		t.Fatalf("a rejected resume must start a new thread, got %q", s.SessionID())
	}
	if res, err := prompt(t, s, nil, "hello"); err != nil || res.StopReason != "end_turn" {
		t.Fatalf("fresh turn = %+v %v", res, err)
	}
}

func TestNewThreadsAreUserSourced(t *testing.T) {
	for _, resume := range []string{"", "thread-gone"} {
		record := filepath.Join(t.TempDir(), "source")
		t.Setenv("GRASP_FAKE_CODEX_START_SOURCE", record)
		open(t, provider.OpenOptions{ResumeSessionID: resume})
		if got, _ := os.ReadFile(record); string(got) != "user" {
			t.Fatalf("resume %q: thread/start threadSource = %q, want user", resume, got)
		}
	}
}

func TestResumeThatFailsOtherwiseIsReported(t *testing.T) {
	installFake(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sess, err := New().Open(context.Background(), ctx, provider.OpenOptions{Cwd: t.TempDir(), ResumeSessionID: "thread-unreadable"}, nil, nil)
	if err == nil {
		_ = sess.Close()
		t.Fatalf("an unreadable thread was replaced by %q", sess.SessionID())
	}
	if !strings.Contains(err.Error(), "failed to read rollout") {
		t.Fatalf("err = %v", err)
	}
}

func TestOpenPassesProcessConfig(t *testing.T) {
	argsFile := installFake(t)
	sess, err := New().Open(context.Background(), context.Background(), provider.OpenOptions{
		Cwd: t.TempDir(), ReasoningEffort: "low", ServiceTier: "fast", CustomArgs: []string{"-c", "x=1"},
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(strings.Split(string(raw), "\n")[1:], " ")
	for _, want := range []string{"-- app-server", "-c x=1", `model_reasoning_effort="low"`, "features.fast_mode=true", `service_tier="fast"`} {
		if !strings.Contains(argv, want) {
			t.Fatalf("argv %q lacks %q", argv, want)
		}
	}
}

func TestOpenFailures(t *testing.T) {
	installFake(t)
	t.Setenv("PATH", t.TempDir())
	if _, err := New().Open(context.Background(), context.Background(), provider.OpenOptions{Cwd: t.TempDir()}, nil, nil); err == nil || !strings.Contains(err.Error(), "not found on PATH") {
		t.Fatalf("missing binary: %v", err)
	}
	installFake(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New().Open(context.Background(), ctx, provider.OpenOptions{Cwd: t.TempDir()}, nil, nil); err == nil || !strings.Contains(err.Error(), "codex initialize") {
		t.Fatalf("cancelled handshake: %v", err)
	}
}

func TestTurnEndsOnlyAfterItsSubagentsStop(t *testing.T) {
	pollSubagents(t, 10*time.Millisecond)
	s, rec := open(t, provider.OpenOptions{})
	res, err := prompt(t, s, nil, "spawn")
	if err != nil || res.StopReason != "end_turn" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	var order []string
	for _, f := range rec.snapshot() {
		if u, ok := f["update"].(map[string]any); ok && u["toolCallId"] == "subagents-turn-1" {
			order = append(order, fmt.Sprint(u["sessionUpdate"], ":", u["status"], ":", u["title"]))
		}
		if f["type"] == "prompt_done" {
			order = append(order, "prompt_done")
		}
	}
	want := []string{"tool_call:in_progress:Waiting for 1 sub-Agents to finish", "tool_call_update:completed:<nil>", "prompt_done"}
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Fatalf("order = %q, want %q", order, want)
	}
	if len(s.subagents) != 0 {
		t.Fatalf("finished subagents still tracked: %v", s.subagents)
	}
}

func TestTurnWaitsForMultiAgentV2Subagents(t *testing.T) {
	pollSubagents(t, 10*time.Millisecond)
	for _, text := range []string{"delegate", "delegate followup"} {
		t.Run(text, func(t *testing.T) {
			s, rec := open(t, provider.OpenOptions{})
			res, err := prompt(t, s, nil, text)
			if err != nil || res.StopReason != "end_turn" {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			if calls := rec.updates("tool_call"); len(calls) != 1 || calls[0]["title"] != "Waiting for 1 sub-Agents to finish" {
				t.Fatalf("the turn ended before its subagent stopped: %v", calls)
			}
		})
	}
}

func TestASubagentReadErrorKeepsWaitingUnlessTheThreadIsGone(t *testing.T) {
	pollSubagents(t, 10*time.Millisecond)
	for _, failing := range []string{"1", "2"} {
		t.Run("internal error on read "+failing, func(t *testing.T) {
			t.Setenv("GRASP_FAKE_CODEX_CHILD_READ_FAIL", failing)
			s, _ := open(t, provider.OpenOptions{})
			if res, err := prompt(t, s, nil, "delegate"); err != nil || res.StopReason != "end_turn" {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			if active, err := s.threadActive(context.Background(), "child-1"); err != nil || active {
				t.Fatalf("the turn ended while its subagent ran: active=%v err=%v", active, err)
			}
		})
	}
	t.Run("thread not found", func(t *testing.T) {
		s, rec := open(t, provider.OpenOptions{})
		if res, err := prompt(t, s, nil, "delegate gone"); err != nil || res.StopReason != "end_turn" {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		if calls := rec.updates("tool_call"); len(calls) != 0 {
			t.Fatalf("waited for a thread the app-server does not know: %v", calls)
		}
	})
}

func TestInterruptWhileWaitingForSubagents(t *testing.T) {
	pollSubagents(t, time.Hour)
	s, _ := open(t, provider.OpenOptions{})
	ctx, cancel := context.WithCancelCause(context.Background())
	time.AfterFunc(100*time.Millisecond, func() { cancel(provider.ErrTurnTimeout) })
	res, err := prompt(t, s, ctx, "spawn")
	if !errors.Is(err, provider.ErrTurnTimeout) || res.StopReason != provider.StopReasonTimeout {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestAppServerExitWhileWaitingForSubagentsFailsTheTurn(t *testing.T) {
	pollSubagents(t, time.Hour)
	s, rec := open(t, provider.OpenOptions{})
	time.AfterFunc(200*time.Millisecond, func() { _ = s.conn.Close() })
	res, err := prompt(t, s, nil, "spawn")
	if err == nil || res.StopReason != "failed" || !strings.Contains(err.Error(), "exited while subagents were running") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	var last string
	for _, f := range rec.snapshot() {
		if u, ok := f["update"].(map[string]any); ok && u["toolCallId"] == "subagents-turn-1" {
			last = fmt.Sprint(u["status"])
		}
	}
	if last != "failed" {
		t.Fatalf("subagent wait left as %q", last)
	}
}

func TestAppServerExitDuringASubagentReadFailsTheTurn(t *testing.T) {
	pollSubagents(t, 10*time.Millisecond)
	t.Setenv("GRASP_FAKE_CODEX_EXIT_ON_CHILD_READ", "2")
	s, _ := open(t, provider.OpenOptions{})
	res, err := prompt(t, s, nil, "spawn")
	if err == nil || res.StopReason != "failed" {
		t.Fatalf("an unknown subagent state ended the turn as %+v %v", res, err)
	}
}

func TestCancelBeforeTheTurnIDArrivesInterruptsTheTurn(t *testing.T) {
	log := filepath.Join(t.TempDir(), "interrupts")
	t.Setenv("GRASP_FAKE_CODEX_INTERRUPTS", log)
	s, _ := open(t, provider.OpenOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	res, err := prompt(t, s, ctx, "slowstart")
	if !errors.Is(err, context.Canceled) || res.StopReason != "cancelled" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	got, _ := os.ReadFile(log)
	if strings.TrimSpace(string(got)) != "turn-1" {
		t.Fatalf("interrupted turns = %q, want turn-1", got)
	}
	if res, err := prompt(t, s, nil, "hello"); err != nil || res.StopReason != "end_turn" {
		t.Fatalf("next turn: %+v %v", res, err)
	}
}

func TestUnansweredTurnStartStopsTheAppServer(t *testing.T) {
	s, _ := open(t, provider.OpenOptions{})
	defer func(d time.Duration) { rpcTimeout = d }(rpcTimeout)
	rpcTimeout = 100 * time.Millisecond
	if res, err := prompt(t, s, nil, "slowstart"); err == nil || res.StopReason != "failed" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	select {
	case <-s.conn.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("an app-server that may still run the turn was kept")
	}
}

func TestAnUnansweredTurnStartKeepsTheCancelCause(t *testing.T) {
	defer func(d time.Duration) { rpcTimeout = d }(rpcTimeout)
	rpcTimeout = 100 * time.Millisecond
	for _, c := range []struct {
		cause error
		stop  string
		done  bool
	}{{provider.ErrTurnRecover, "recover", false}, {provider.ErrTurnTimeout, "timeout", true}, {provider.ErrTurnStuck, "stuck", true}} {
		s, rec := open(t, provider.OpenOptions{})
		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(c.cause)
		res, err := prompt(t, s, ctx, "slowstart")
		if !errors.Is(err, c.cause) || res.StopReason != c.stop || (len(rec.ofType("prompt_done")) == 1) != c.done {
			t.Fatalf("cause %v: %+v %v", c.cause, res, err)
		}
	}
}

func TestCancelWhileWaitingForSubagentsStopsThemFirst(t *testing.T) {
	pollSubagents(t, 10*time.Millisecond)
	s, rec := open(t, provider.OpenOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		defer cancel()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			for _, u := range rec.updates("tool_call") {
				if u["toolCallId"] == "subagents-turn-1" {
					return
				}
			}
		}
	}()
	if res, err := prompt(t, s, ctx, "spawn stubborn"); !errors.Is(err, context.Canceled) || res.StopReason != "cancelled" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if running := s.runningSubagents(context.Background()); len(running) != 0 {
		t.Fatalf("prompt_done sent with subagents running: %v", running)
	}
}

func TestAFailedTurnStopsItsSubagents(t *testing.T) {
	pollSubagents(t, 10*time.Millisecond)
	s, _ := open(t, provider.OpenOptions{})
	if res, err := prompt(t, s, nil, "spawn stubborn broken"); err == nil || res.StopReason != "failed" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if running := s.runningSubagents(context.Background()); len(running) != 0 {
		t.Fatalf("prompt_done sent with subagents running: %v", running)
	}
}

func pollSubagents(t *testing.T, every time.Duration) {
	old := provider.SubagentPoll
	provider.SubagentPoll = every
	t.Cleanup(func() { provider.SubagentPoll = old })
}

func TestThreadTitleScopedToRoot(t *testing.T) {
	var r recorder
	s := &session{threadID: "root", onEvent: r.add}
	notify := func(id, title string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]string{"threadId": id, "threadName": title})
		s.applyNotification(notification{Method: "thread/name/updated", Params: raw})
	}
	notify("root", "Idle title")
	notify("child", "Child title")
	if len(s.pendingTitles) != 1 || s.pendingTitles[0] != "Idle title" || len(r.snapshot()) != 0 {
		t.Fatalf("unexpected idle event: %+v", r.snapshot())
	}
	s.turn = &activeTurn{id: "active"}
	notify("child", "Child title")
	notify("root", "Root title")
	u := r.updates("session_info_update")
	if len(u) != 1 || u[0]["title"] != "Root title" {
		t.Fatalf("updates: %+v", u)
	}
}

func TestIdleTitleOrder(t *testing.T) {
	s, r := open(t, provider.OpenOptions{})
	for _, title := range []string{"First name", "First name", "New Chat"} {
		raw, _ := json.Marshal(map[string]string{"threadId": s.SessionID(), "threadName": title})
		s.applyNotification(notification{Method: "thread/name/updated", Params: raw})
	}
	for range 2 {
		if _, err := prompt(t, s, nil, "hello"); err != nil {
			t.Fatal(err)
		}
	}
	got := r.updates("session_info_update")
	if len(got) != 2 || got[0]["title"] != "First name" || got[1]["title"] != "New Chat" {
		t.Fatalf("idle titles: %+v", got)
	}
}
