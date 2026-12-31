//go:build linux

package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/acp"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
)

type fixtureTurn string

func (v fixtureTurn) ForRunner() string { return "synthetic-turn-" + string(v) }

// Extract the same files that the guest installs from the runtime bundle.
func stdioProject(t *testing.T) (*gateway.Sandbox, string) {
	t.Helper()
	dir := t.TempDir()
	root, err := filepath.Abs("../../../sandbox-gateway/sandbox")
	if err != nil {
		t.Fatal(err)
	}
	bundle := os.Getenv("GRASP_RUNTIME_BUNDLE")
	if bundle == "" {
		build := exec.Command(filepath.Join(root, "../../scripts/build-sandbox-runtime.sh"), dir)
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build runtime: %v: %s", err, out)
		}
		bundle = filepath.Join(dir, "sandbox-runtime.tgz")
	}
	if out, err := exec.Command("tar", "-C", dir, "-xzf", bundle, "./bin", "./share/backend/web").CombinedOutput(); err != nil {
		t.Fatalf("extract runtime: %v: %s", err, out)
	}
	bin := filepath.Join(dir, "bin")
	cmd := exec.Command(filepath.Join(bin, "grasp-runner"), "mcp", "--stdio")
	cmd.Env = []string{"HOME=" + dir, "GRASP_CHAT_WORKER=one"}
	if err := cmd.Run(); err == nil {
		t.Fatal("unrelated process impersonated a Worker")
	}
	return gateway.LaunchLocalProject(t, filepath.Join(dir, "share/backend"), dir, filepath.Join(bin, "backend")), bin
}

type historyOutcome struct {
	result *gateway.ChatResult
	err    error
	events string
}

func startHistoryTurn(ctx context.Context, endpoint string, client *gateway.ACPClient, op string, epoch int64) (context.CancelCauseFunc, <-chan struct{}, <-chan historyOutcome) {
	run, stop := context.WithCancelCause(ctx)
	run = gateway.WithExecution(gateway.WithWorkerGeneration(run, client.WorkerGeneration()), op, epoch)
	run = gateway.WithPlatformEndpoint(run, endpoint+"/mcp/sessions/"+client.ChatID())
	run = gateway.WithPlatformToken(run, fixtureTurn(op))
	started := make(chan struct{}, 1)
	done := make(chan historyOutcome, 1)
	go func() {
		var events strings.Builder
		result, err := client.StartTurn(run, "read history", nil, func(raw json.RawMessage) {
			events.Write(raw)
			if strings.Contains(string(raw), "grasp-tool/get_history") {
				select {
				case started <- struct{}{}:
				default:
				}
			}
		})
		done <- historyOutcome{result, err, events.String()}
	}()
	return stop, started, done
}

func checkHistoryTurn(t *testing.T, out historyOutcome, chat string) {
	t.Helper()
	if out.err != nil || out.result == nil || !strings.Contains(out.result.VisibleText(), "history for "+chat) || len(out.result.ToolCalls) != 1 ||
		out.result.ToolCalls[0].Title != "grasp-tool/get_history" || out.result.ToolCalls[0].Status != "completed" ||
		!strings.Contains(out.events, "tool_call_update") || strings.Contains(out.events, "synthetic-turn-") ||
		strings.Contains(out.events, "/mcp/sessions/") || strings.Contains(out.events, "late result") {
		t.Fatalf("missing native tool event or wrong history for %s: %v", chat, out.err)
	}
}

type delayedHistory struct {
	onCall                            func(string)
	test                              context.Context
	calls                             atomic.Int32
	held, release, blocked, cancelled chan struct{}
	next, returned                    chan struct{}
}

func newDelayedHistory(test context.Context) *delayedHistory {
	return &delayedHistory{
		test: test,
		held: make(chan struct{}), release: make(chan struct{}),
		blocked: make(chan struct{}), cancelled: make(chan struct{}),
		next: make(chan struct{}), returned: make(chan struct{}),
	}
}

func (f *delayedHistory) invoke(ctx context.Context, call toolapi.Invocation) (string, bool) {
	f.calls.Add(1)
	if f.onCall != nil {
		f.onCall(call.Token)
	}
	switch call.Token {
	case fixtureTurn("one-first").ForRunner(), fixtureTurn("two-held").ForRunner():
		close(f.held)
		select {
		case <-f.release:
		case <-f.test.Done():
			return "", true
		case <-ctx.Done():
			return "", true
		}
	case fixtureTurn("one-cancel").ForRunner():
		close(f.blocked)
		select {
		case <-ctx.Done():
			close(f.cancelled)
		case <-f.test.Done():
		}
		// Hold the response even after the transport has cancelled it.
		// Release only when another operation has invoked this same tool.
		select {
		case <-f.next:
		case <-f.test.Done():
		}
		close(f.returned)
		return "late result", false
	case fixtureTurn("one-last").ForRunner():
		close(f.next)
		select {
		case <-f.returned:
		case <-f.test.Done():
			return "", true
		}
	}
	return "history for " + call.SessionID, false
}

func historyProject(t *testing.T, ctx context.Context, sandbox *gateway.Sandbox, bin string, f *delayedHistory) (string, func(string) *gateway.ACPClient) {
	t.Helper()
	endpoint, open := historyChannel(t, ctx, sandbox, bin, f)
	return endpoint, func(id string) *gateway.ACPClient { return open(id, nil) }
}

func historyChannel(t *testing.T, ctx context.Context, sandbox *gateway.Sandbox, bin string, f *delayedHistory) (string, func(string, *gateway.ACPClient) *gateway.ACPClient) {
	t.Helper()
	cli, err := os.ReadFile("testdata/stdio-agent.py")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "codex"), cli, 0700); err != nil {
		t.Fatal(err)
	}
	if err := gateway.WaitForACPReady(ctx, sandbox.Host, sandbox.Port, sandbox.Password, 10*time.Second); err != nil {
		t.Fatal(err)
	}

	// Only the backing history data and the durable permission lookup are
	// synthetic. The HTTP handler, catalog and permission checks are real.
	caps := &grants.AgentCapabilities{Tools: []string{"get_history"}}
	h := mcp.NewTransport()
	inputs := h.ToolInputs()
	inputs.Conversation.GetHistory = f.invoke
	srv := serveHistory(t, h, inputs, caps)
	home, err := gateway.BuildConfigHome(gateway.ConfigHomeSpec{Backends: []clicatalog.Backend{clicatalog.BackendCodex}, MCP: []gateway.MCPServerSpec{gateway.PlatformMCP()}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	spec := gateway.Spec{Env: map[string]string{"AGENT_PROVIDER": "codex", "PATH": bin + ":/usr/bin:/bin"}, ConfigHome: home, PlatformTools: h.PlatformTools(caps)}
	return srv.URL, func(chat string, prior *gateway.ACPClient) *gateway.ACPClient {
		t.Helper()
		client, err := sandbox.OpenOrReuseChat(ctx, chat, spec, sandbox.WorkspaceDir, runtime.MCPServersJSON([]gateway.MCPServerSpec{gateway.PlatformMCP()}), caps.Tools, prior)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(client.Close)
		return client
	}
}

func waitHistory(t *testing.T, ctx context.Context, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-ctx.Done():
		t.Fatal("missing history request or cancellation")
	}
}

// Use the packaged Runner, gateway, Worker and platform tool. A second
// operation must run with its own grant and cannot open another Turn stream.
func TestReleasedChannelReusesSocketAndRotatesGrant(t *testing.T) {
	sandbox, bin := stdioProject(t)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	f := newDelayedHistory(ctx)
	tokens := make(chan string, 8)
	f.onCall = func(token string) { tokens <- token }
	endpoint, open := historyChannel(t, ctx, sandbox, bin, f)
	client := open("shared", nil)
	for i, turn := range []string{"shared-a", "shared-b", "shared-c"} {
		if i > 0 {
			if !client.ProbeReleased(ctx, sandbox.ACP().WithChatID("shared")) {
				t.Fatal("released connection failed the Runner readiness check")
			}
			if next := open("shared", client); next != client {
				t.Fatal("replaced a healthy released client")
			}
			client.WithTurnDialer(func(context.Context, string) (net.Conn, error) {
				t.Error("opened an extra Turn stream")
				return nil, errors.New("unexpected redial")
			})
		}
		run, position := channelHistory(t, ctx, endpoint, client, turn, int64(i+1))
		if len(tokens) != 1 || <-tokens != fixtureTurn(turn).ForRunner() {
			t.Fatal("tool call used the wrong turn grant")
		}
		if client.ReusableBy(client) {
			t.Fatal("unconfirmed delivery enabled reuse")
		}
		if err := client.ConfirmTurn(run, "reply:"+turn, position); err != nil {
			t.Fatal(err)
		}
	}
	client.Close()
	if next := open("shared", client); next == client || !next.IsConnected() {
		t.Fatal("did not replace the closed channel")
	}
}

func channelHistory(t *testing.T, ctx context.Context, endpoint string, client *gateway.ACPClient, turn string, epoch int64) (context.Context, int) {
	t.Helper()
	run := gateway.WithExecution(gateway.WithWorkerGeneration(ctx, client.WorkerGeneration()), turn, epoch)
	run = gateway.WithPlatformEndpoint(run, endpoint+"/mcp/sessions/"+client.ChatID())
	run = gateway.WithPlatformToken(run, fixtureTurn(turn))
	var frames []json.RawMessage
	var events strings.Builder
	result, err := client.StartTurn(run, "read history", nil, func(raw json.RawMessage) {
		frames = append(frames, raw)
		events.Write(raw)
	})
	checkHistoryTurn(t, historyOutcome{result, err, events.String()}, client.ChatID())
	return run, gateway.FinalPosition(turn, frames)
}

func TestReleasedChannelTakeoverObservesSecondOperationOnce(t *testing.T) {
	sandbox, bin := stdioProject(t)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	f := newDelayedHistory(ctx)
	endpoint, open := historyChannel(t, ctx, sandbox, bin, f)
	client := open("two", nil)
	run, position := channelHistory(t, ctx, endpoint, client, "two-warmup", 1)
	if err := client.ConfirmTurn(run, "reply:two-warmup", position); err != nil {
		t.Fatal(err)
	}
	if open("two", client) != client {
		t.Fatal("lost the original channel")
	}
	lose, started, done := startHistoryTurn(ctx, endpoint, client, "two-held", 2)
	waitHistory(t, ctx, f.held)
	waitHistory(t, ctx, started)
	lose(message.ErrExecutionLost)
	if !errors.Is((<-done).err, acp.ErrResumePending) {
		t.Fatal("loss of ownership cancelled or retried a running tool")
	}
	client.Close()
	observer := sandbox.ACP().WithChatID("two")
	defer observer.Close()
	close(f.release)
	var events strings.Builder
	observe := gateway.WithExecution(gateway.WithWorkerGeneration(ctx, client.WorkerGeneration()), "two-held", 3)
	result, err := observer.ResumeTurn(observe, "two-held", func(raw json.RawMessage) { events.Write(raw) })
	checkHistoryTurn(t, historyOutcome{result, err, events.String()}, "two")
	if f.calls.Load() != 2 || observer.ReusableBy(client) {
		t.Fatal("takeover replayed the tool or promoted a read-only socket")
	}
}

// The Codex app-server double discovers tools before the prompt. It emits
// the native completion event only after the real stdio client gets a result.
func TestPlatformStdioRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	sandbox, bin := stdioProject(t)
	f := newDelayedHistory(ctx)
	endpoint, open := historyProject(t, ctx, sandbox, bin, f)
	a, b := open("one"), open("two")
	if a.WorkerGeneration() == b.WorkerGeneration() || f.calls.Load() != 0 {
		t.Fatal("unexpected Worker sharing or pre-prompt invocation")
	}
	lose, firstEvent, first := startHistoryTurn(ctx, endpoint, a, "one-first", 1)
	waitHistory(t, ctx, f.held)
	waitHistory(t, ctx, firstEvent)
	firstProcesses := watchChat(t, bin, "one")
	_, _, sibling := startHistoryTurn(ctx, endpoint, b, "two-first", 1)
	checkHistoryTurn(t, <-sibling, "two")
	lose(message.ErrExecutionLost)
	if !errors.Is((<-first).err, acp.ErrResumePending) {
		t.Fatal("lost controller cancelled the operation")
	}
	a.Close()
	observer := sandbox.ACP().WithChatID("one")
	t.Cleanup(observer.Close)
	close(f.release)
	var replay strings.Builder
	result, err := observer.ResumeTurn(gateway.WithExecution(gateway.WithWorkerGeneration(ctx, a.WorkerGeneration()), "one-first", 2), "one-first", func(frame json.RawMessage) { replay.Write(frame) })
	checkHistoryTurn(t, historyOutcome{result, err, replay.String()}, "one")
	observer.Close()
	reused := open("one")
	if reused.WorkerGeneration() != a.WorkerGeneration() || reused.SessionID() != a.SessionID() {
		t.Fatal("Worker or native process was replaced")
	}
	requireRunning(t, firstProcesses.worker, firstProcesses.cli, firstProcesses.stdio)
	stop, cancelEvent, pending := startHistoryTurn(ctx, endpoint, reused, "one-cancel", 3)
	// The handler may run before the start receipt reaches the controller.
	// Cancel an admitted, observed native invocation, not the opening handshake.
	waitHistory(t, ctx, f.blocked)
	waitHistory(t, ctx, cancelEvent)
	waitExited(t, firstProcesses.cli, firstProcesses.stdio)
	secondProcesses := watchChat(t, bin, "one")
	stop(context.Canceled)
	if out := <-pending; out.result == nil || !out.result.Interrupted || strings.Contains(out.events, "late result") {
		t.Fatalf("cancel lost or delivered stale result, missing result=%t err=%v", out.result == nil, out.err)
	}
	waitHistory(t, ctx, f.cancelled)
	reused.Close()
	next := open("one")
	if next.WorkerGeneration() != a.WorkerGeneration() {
		t.Fatal("cancel replaced the Worker")
	}
	_, _, final := startHistoryTurn(ctx, endpoint, next, "one-last", 4)
	checkHistoryTurn(t, <-final, "one")
	waitExited(t, secondProcesses.cli, secondProcesses.stdio)
	requireRunning(t, firstProcesses.worker)
	if next.SessionID() != a.SessionID() {
		t.Fatal("refresh lost the native conversation")
	}
	if f.calls.Load() != 4 {
		t.Fatalf("got %d real history calls, want 4", f.calls.Load())
	}
}

// Exercise the same model assertions as the switching suite with an installed
// CLI. The original message is available only through the real history tool.
func TestPlatformNativeHistory(t *testing.T) {
	if os.Getenv("GRASP_PROJECT_E2E") != "1" {
		t.Skip("set GRASP_PROJECT_E2E=1 with dsh and Node installed")
	}
	sandbox, bin := stdioProject(t)
	checkNativeHistory(t, sandbox, bin, "deepseek_harness")
}

// The native binaries must use only the loopback assertion model.
func TestPlatformNativeClientHistory(t *testing.T) {
	if os.Getenv("GRASP_PROJECT_E2E") != "1" {
		t.Skip("set GRASP_PROJECT_E2E=1 with the native CLIs installed")
	}
	for _, agent := range []string{"codex", "opencode", "claude_code", "codebuddy"} {
		t.Run(agent, func(t *testing.T) {
			sandbox, bin := stdioProject(t)
			checkNativeHistory(t, sandbox, bin, agent)
		})
	}
}

// Exercise both entry points installed by agent-e2e-sandbox.Dockerfile. The
// actual SDK bridge and ACP providers receive the generated MCP selection.
func TestPlatformAgentMatrixHistory(t *testing.T) {
	sandbox, bin := stdioProject(t)
	for _, agent := range []string{"cursor", "trae", "kimi_code"} {
		t.Run(agent, func(t *testing.T) {
			checkNativeHistory(t, sandbox, bin, agent)
			checkAgentFiles(t, filepath.Join(filepath.Dir(bin), ".grasp", "chats"))
			checkAgentFiles(t, sandbox.WorkspaceDir)
		})
	}
}

func checkAgentFiles(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		if bytes.Contains(data, []byte("synthetic-turn-")) || bytes.Contains(data, []byte("/mcp/sessions/")) {
			return errors.New("turn credential in Agent files")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func checkNativeHistory(t *testing.T, sandbox *gateway.Sandbox, bin, agent string) {
	t.Helper()
	root, err := filepath.Abs("../../../sandbox-gateway/sandbox")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if err := gateway.WaitForACPReady(ctx, sandbox.Host, sandbox.Port, sandbox.Password, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	reuse := agent == "cursor" || agent == "codex"
	count := 2
	if reuse {
		count = 12 // Ten warm prompts and two after a Worker restart.
	}
	if agent == "codex" {
		count += 5
	}
	spec := historySpec(t, root, bin, agent, count)
	if reuse {
		recordAgentStarts(t, spec.Env, agent)
	}
	h := mcp.NewTransport()
	caps := &grants.AgentCapabilities{Tools: []string{"get_history"}}
	var calls atomic.Int32
	inputs := h.ToolInputs()
	read := history.GetHistory(h.RequireSession, func(_ context.Context, id string, _ message.ConversationHistoryRequest) (message.ConversationHistoryPage, error) {
		calls.Add(1)
		return message.ConversationHistoryPage{
			ConversationID: id, HistoryVersion: "snapshot",
			Messages: []message.ConversationHistoryMessage{{ID: "prior", Role: "user", Content: "original-local-requirement"}},
		}, nil
	})
	inputs.Conversation.GetHistory = func(ctx context.Context, call toolapi.Invocation) (string, bool) {
		if call.Token != fixtureTurn(fmt.Sprintf("%s-read%d", agent, calls.Load()+1)).ForRunner() {
			t.Error("received a grant from another prompt")
		}
		return read(ctx, call)
	}
	srv := serveHistory(t, h, inputs, caps)
	spec.PlatformTools = h.PlatformTools(caps)
	spec.ConfigHome, err = gateway.BuildConfigHome(gateway.ConfigHomeSpec{
		Backends: []clicatalog.Backend{clicatalog.NormalizeBackend(agent)},
		MCP:      []gateway.MCPServerSpec{gateway.PlatformMCP()},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(spec.ConfigHome) }()
	config := runtime.MCPServersJSON([]gateway.MCPServerSpec{gateway.PlatformMCP()})
	open := func(prior *gateway.ACPClient) *gateway.ACPClient {
		t.Helper()
		client, err := sandbox.OpenOrReuseChat(ctx, agent, spec, sandbox.WorkspaceDir, config, caps.Tools, prior)
		if err != nil {
			t.Fatal(err)
		}
		if client != prior {
			t.Cleanup(client.Close)
		}
		return client
	}
	run := gateway.WithPlatformEndpoint(ctx, srv.URL+"/mcp/sessions/"+agent)
	client := open(nil)
	if reuse {
		readWarmHistory(t, run, client, bin, &calls, 1, 10, open)
		client.Close()
		if err := sandbox.CloseChat(ctx, agent); err != nil {
			t.Fatal(err)
		}
		resumed := open(nil)
		if resumed.WorkerGeneration() == client.WorkerGeneration() || resumed.SessionID() != client.SessionID() {
			t.Fatal("expected a new worker on the original conversation")
		}
		readWarmHistory(t, run, resumed, bin, &calls, 11, 12, open)
		if agent == "codex" {
			checkCodexCatalog(t, run, resumed, &calls, spec.Env["GRASP_MODEL_CONNECTION"], func(prior *gateway.ACPClient, names []string, edit bool) *gateway.ACPClient {
				caps = &grants.AgentCapabilities{Tools: names}
				spec.PlatformTools = h.PlatformTools(caps)
				if edit {
					spec.PlatformTools[0]["description"] = "Read prior conversation messages."
				}
				return open(prior)
			})
		}
	} else {
		checkLegacyHistory(t, run, client, bin, agent, &calls)
	}
	checkAgentFiles(t, spec.ConfigHome)
	if err := sandbox.CloseChat(ctx, agent); err != nil {
		t.Fatal(err)
	}
	checkAgentFiles(t, filepath.Join(filepath.Dir(bin), ".grasp", "chats", agent))
}

func checkLegacyHistory(t *testing.T, run context.Context, client *gateway.ACPClient, bin, agent string, calls *atomic.Int32) {
	t.Helper()
	readNativeHistory(t, run, client, calls, 1)
	if agent != "deepseek_harness" {
		session := client.SessionID()
		if agent == "claude_code" || agent == "codebuddy" {
			// The first receipt predates the one-shot CLI's session ID.
			session = savedSession(t, bin, agent)
		}
		readNativeHistory(t, run, client, calls, 2)
		if client.SessionID() != session {
			t.Fatal("lost native conversation on the second prompt")
		}
	}
}

// Assert the actual tools sent to the model, including duplicate stdio entries
// that would go unnoticed if the model happened to select a working alias.
func checkCodexCatalog(t *testing.T, ctx context.Context, client *gateway.ACPClient, calls *atomic.Int32, connection string, bind func(*gateway.ACPClient, []string, bool) *gateway.ACPClient) {
	t.Helper()
	for i, names := range [][]string{{"get_history", "ask_question"}, {"get_history"}, {"get_history"}, {"get_history"}} {
		prev := client
		client = bind(prev, names, i >= 2)
		if (client == prev) != (i == 3) {
			t.Fatal("unexpected channel reuse on catalog update")
		}
		readNativeHistory(t, ctx, client, calls, int64(13+i))
	}
	client = bind(client, nil, false)
	const op = "codex-read17"
	run := gateway.WithExecution(gateway.WithWorkerGeneration(ctx, client.WorkerGeneration()), op, 17)
	var frames []json.RawMessage
	result, err := client.StartTurn(gateway.WithPlatformToken(run, fixtureTurn(op)), "[GRASP_MOCK run=history turn=read17] Verify history only.", nil, func(raw json.RawMessage) { frames = append(frames, bytes.Clone(raw)) })
	if err != nil || result == nil || result.SessionReset || !strings.Contains(result.VisibleText(), "HISTORY_SUCCESS_17") {
		t.Fatal("lost conversation after revoking all tools", err)
	}
	if err := client.ConfirmTurn(run, "reply:"+op, gateway.FinalPosition(op, frames)); err != nil {
		t.Fatal(err)
	}
	checkModelTools(t, ctx, connection)
}

func checkModelTools(t *testing.T, ctx context.Context, connection string) {
	t.Helper()
	var model struct{ BaseURL string }
	if json.Unmarshal([]byte(connection), &model) != nil || !strings.HasPrefix(model.BaseURL, "http://127.0.0.1:") {
		t.Fatal("expected local model")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(model.BaseURL, "/v1")+"/__mock/report", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var report struct {
		Requests []struct {
			Turn           string
			AvailableTools []string
		}
	}
	if err := json.NewDecoder(res.Body).Decode(&report); err != nil {
		t.Fatal(err)
	}
	expected := map[string][]string{
		"read13": {"grasp-tool_ask_question", "grasp-tool_get_history"},
		"read14": {"grasp-tool_get_history"},
		"read15": {"grasp-tool_get_history"},
		"read16": {"grasp-tool_get_history"},
		"read17": nil,
	}
	seen := map[string]bool{}
	for _, r := range report.Requests {
		want, ok := expected[r.Turn]
		if !ok {
			continue
		}
		seen[r.Turn] = true
		var got []string
		for _, name := range r.AvailableTools {
			if strings.HasSuffix(name, "get_history") || strings.HasSuffix(name, "ask_question") {
				got = append(got, name)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: model saw %v, want %v", r.Turn, got, want)
		}
	}
	if len(seen) != len(expected) {
		t.Fatalf("incomplete tool evidence: %v", seen)
	}
}

func historySpec(t *testing.T, root, bin, agent string, count int) gateway.Spec {
	t.Helper()
	turns := make([]string, count)
	for i := range turns {
		prior := ""
		if agent == "codex" && i >= 12 {
			prior = fmt.Sprintf(`"assert":[{"source":"prior_context","contains":"HISTORY_SUCCESS_%d"}],`, i)
		}
		turns[i] = fmt.Sprintf(`{"id":"read%d",%s"actions":[{"kind":"history","paginate":true,"expectRole":"user",
			"arguments":{"view":"messages","limit":50},"expect":["original-local-requirement"]}],
			"reply":"HISTORY_SUCCESS_%d"}`, i+1, prior, i+1)
	}
	if agent == "codex" {
		turns[16] = `{"id":"read17","assert":[{"source":"prior_context","contains":"HISTORY_SUCCESS_16"}],"reply":"HISTORY_SUCCESS_17"}`
	}
	scenario := `{"id":"history","turns":[` + strings.Join(turns, ",") + `]}`
	protocol := "openai-chat-completions"
	switch agent {
	case "codex":
		protocol = "openai-responses"
	case "claude_code":
		protocol = "anthropic-messages"
	}
	spec := gateway.ScenarioSpec(t, root, t.TempDir(), "", scenario)(agent, protocol)
	spec.Env["IS_SANDBOX"] = "1"
	switch agent {
	case "cursor", "trae", "kimi_code":
		spec.Env = matrixEnv(t, filepath.Join(root, "..", "scripts"), bin, agent, spec.Env["GRASP_MODEL_CONNECTION"])
	}
	return spec
}

func readWarmHistory(t *testing.T, ctx context.Context, client *gateway.ACPClient, bin string, calls *atomic.Int32, first, last int64, rebind func(*gateway.ACPClient) *gateway.ACPClient) {
	t.Helper()
	session, generation := client.SessionID(), client.WorkerGeneration()
	stillRunning := watchNativeAgent(t, bin, client.ChatID())
	readNativeHistory(t, ctx, client, calls, first)
	client.WithTurnDialer(func(context.Context, string) (net.Conn, error) {
		t.Error("opened another Turn stream")
		return nil, errors.New("unexpected redial")
	})
	for i := first + 1; i <= last; i++ {
		if !client.ProbeReleased(ctx, client) || rebind(client) != client {
			t.Fatalf("could not reuse the confirmed channel for turn %d", i)
		}
		readNativeHistory(t, ctx, client, calls, i)
		if client.SessionID() != session || client.WorkerGeneration() != generation {
			t.Fatal("lost native conversation or worker between prompts")
		}
		stillRunning()
	}
}

func savedSession(t *testing.T, bin, agent string) string {
	t.Helper()
	path := filepath.Join(filepath.Dir(bin), ".grasp", "chats", agent, ".grasp", "agent-session.json")
	var snapshot struct {
		Session string
		History bool
	}
	sandboxtest.WaitFor(t, "native session snapshot", func() bool {
		raw, err := os.ReadFile(path)
		return err == nil && json.Unmarshal(raw, &snapshot) == nil && snapshot.History && snapshot.Session != ""
	})
	return snapshot.Session
}

func readNativeHistory(t *testing.T, ctx context.Context, client *gateway.ACPClient, calls *atomic.Int32, epoch int64) {
	t.Helper()
	turn := fmt.Sprintf("read%d", epoch)
	expected := fmt.Sprintf("HISTORY_SUCCESS_%d", epoch)
	op := client.ChatID() + "-" + turn
	run := gateway.WithExecution(gateway.WithWorkerGeneration(ctx, client.WorkerGeneration()), op, epoch)
	var events bytes.Buffer
	text := "[GRASP_MOCK run=history turn=" + turn + "] Read the original requirement."
	var frames []json.RawMessage
	result, err := client.StartTurn(gateway.WithPlatformToken(run, fixtureTurn(op)), text, nil, func(raw json.RawMessage) {
		frames = append(frames, bytes.Clone(raw))
		events.Write(raw)
	})
	if bytes.Contains(events.Bytes(), []byte("synthetic-turn-")) || bytes.Contains(events.Bytes(), []byte("/mcp/sessions/")) {
		t.Fatal("turn credential in native events")
	}
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.SessionReset || result.Interrupted || result.Failed {
		t.Fatal("native provider lost or failed the turn")
	}
	if int64(calls.Load()) != epoch || !strings.Contains(result.VisibleText(), expected) {
		t.Fatalf("missing history invocation or model verification, calls=%d tools=%d", calls.Load(), len(result.ToolCalls))
	}
	if client.ChatID() == "cursor" || client.ChatID() == "codex" {
		if err := client.ConfirmTurn(run, "reply:"+op, gateway.FinalPosition(op, frames)); err != nil {
			t.Fatal(err)
		}
	}
	if client.ChatID() == "codebuddy" {
		checkDeferredHistory(t, result.ToolCalls)
		return
	}
	for _, call := range result.ToolCalls {
		if strings.Contains(call.Title, "get_history") && call.Status == message.ToolCallStatusCompleted {
			return
		}
	}
	t.Fatal("missing native history completion")
}

func checkDeferredHistory(t *testing.T, calls []acp.ACPToolCall) {
	t.Helper()
	var input struct {
		ToolName string
		Params   struct {
			View  string
			Limit int
		}
	}
	if len(calls) != 2 || calls[0].Title != "ToolSearch" || calls[0].Status != message.ToolCallStatusCompleted ||
		calls[1].Title != "DeferExecuteTool" || calls[1].Status != message.ToolCallStatusCompleted ||
		json.Unmarshal(calls[1].RawInput, &input) != nil || input.ToolName != "mcp__grasp-tool__get_history" ||
		input.Params.View != "messages" || input.Params.Limit != 50 {
		t.Fatal("missing CodeBuddy discovery and deferred history completion")
	}
}

func serveHistory(t *testing.T, h *mcp.Host, inputs mcp.ToolInputs, caps *grants.AgentCapabilities) *httptest.Server {
	t.Helper()
	if err := h.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	if err := h.BindPlatform(func(ctx context.Context, id, token string) (context.Context, *grants.AgentCapabilities, error) {
		if !strings.HasPrefix(token, fixtureTurn(id+"-").ForRunner()) {
			return ctx, nil, mcp.ErrUnauthorized
		}
		return ctx, caps, nil
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeSessionHTTP(w, r, strings.TrimPrefix(r.URL.Path, "/mcp/sessions/"), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func matrixEnv(t *testing.T, scripts, bin, agent, connection string) map[string]string {
	t.Helper()
	var model struct{ BaseURL string }
	if json.Unmarshal([]byte(connection), &model) != nil || !strings.HasPrefix(model.BaseURL, "http://127.0.0.1:") {
		t.Fatal("missing local model")
	}
	env := map[string]string{"AGENT_PROVIDER": agent, "GRASP_CI_MOCK_URL": strings.TrimSuffix(model.BaseURL, "/v1")}
	fixture := filepath.Join(scripts, "agent-platform-wire-fixture.mjs")
	if agent == "cursor" {
		sdk := t.TempDir()
		pkg := filepath.Join(sdk, "node_modules", "@cursor", "sdk")
		if err := os.MkdirAll(pkg, 0700); err != nil {
			t.Fatal(err)
		}
		standin, err := os.ReadFile(filepath.Join(scripts, "agent-cursor-sdk-fixture.cjs"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pkg, "index.js"), standin, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"@cursor/sdk","main":"index.js"}`), 0600); err != nil {
			t.Fatal(err)
		}
		env["GRASP_CURSOR_SDK_DIR"] = sdk
		env["GRASP_CURSOR_SDK_FIXTURE"] = fixture
		env["ACP_BRIDGE_MODEL"] = "gpt-5.5"
		env["CURSOR_API_KEY"] = "synthetic-cursor"
		return env
	}
	name := "traecli"
	if agent == "kimi_code" {
		name = "kimi"
		env["KIMI_CODE_API_KEY"] = "synthetic-kimi"
		env["ACP_BRIDGE_MODEL"] = "k3.1-pro"
	} else {
		env["TRAECLI_PERSONAL_ACCESS_TOKEN"] = "synthetic-trae"
		env["ACP_BRIDGE_MODEL"] = "gpt-5"
	}
	script := "#!/bin/sh\nexec node \"$WIRE_FIXTURE\" \"$AGENT_PROVIDER\" \"$@\"\n"
	env["WIRE_FIXTURE"] = fixture
	if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return env
}
