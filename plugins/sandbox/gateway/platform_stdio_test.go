//go:build linux

package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/acp"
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
		!strings.Contains(out.events, "tool_call_update") || strings.Contains(out.events, "synthetic-turn-") {
		t.Fatalf("missing native tool event or wrong history for %s: %v", chat, out.err)
	}
}

type delayedHistory struct {
	test                              context.Context
	calls                             atomic.Int32
	held, release, blocked, cancelled chan struct{}
}

func newDelayedHistory(test context.Context) *delayedHistory {
	return &delayedHistory{
		test: test,
		held: make(chan struct{}), release: make(chan struct{}),
		blocked: make(chan struct{}), cancelled: make(chan struct{}),
	}
}

func (f *delayedHistory) invoke(ctx context.Context, call toolapi.Invocation) (string, bool) {
	f.calls.Add(1)
	switch call.Token {
	case fixtureTurn("one-first").ForRunner():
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
		return "late result", false
	}
	return "history for " + call.SessionID, false
}

// The Codex app-server double discovers tools before the prompt. It emits
// the native completion event only after the real stdio client gets a result.
func TestPlatformStdioRoundTrip(t *testing.T) {
	sandbox, bin := stdioProject(t)
	cli, err := os.ReadFile("testdata/stdio-agent.py")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "codex"), cli, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	if err := gateway.WaitForACPReady(ctx, sandbox.Host, sandbox.Port, sandbox.Password, 10*time.Second); err != nil {
		t.Fatal(err)
	}

	// Only the backing history data and the durable permission lookup are
	// synthetic. The HTTP handler, catalog and permission checks are real.
	caps := &grants.AgentCapabilities{Tools: []string{"get_history"}}
	h := mcp.NewTransport()
	f := newDelayedHistory(t.Context())
	inputs := h.ToolInputs()
	inputs.Conversation.GetHistory = f.invoke
	srv := serveHistory(t, h, inputs, caps)
	home, err := gateway.BuildConfigHome(gateway.ConfigHomeSpec{Codex: true, MCP: []gateway.MCPServerSpec{gateway.PlatformMCP()}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(home) }()
	spec := gateway.Spec{Env: map[string]string{"AGENT_PROVIDER": "codex", "PATH": bin + ":/usr/bin:/bin"}, ConfigHome: home, PlatformTools: h.PlatformTools(caps)}
	open := func(chat string) *gateway.ACPClient {
		t.Helper()
		client, err := sandbox.OpenChat(ctx, chat, spec, sandbox.WorkspaceDir, runtime.MCPServersJSON([]gateway.MCPServerSpec{gateway.PlatformMCP()}), caps.Tools)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(client.Close)
		return client
	}
	a, b := open("one"), open("two")
	if a.WorkerGeneration() == b.WorkerGeneration() || f.calls.Load() != 0 {
		t.Fatal("unexpected Worker sharing or pre-prompt invocation")
	}
	wait := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatal("missing history request or cancellation")
		}
	}

	lose, firstEvent, first := startHistoryTurn(ctx, srv.URL, a, "one-first", 1)
	wait(f.held)
	wait(firstEvent)
	_, _, sibling := startHistoryTurn(ctx, srv.URL, b, "two-first", 1)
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
	stop, cancelEvent, pending := startHistoryTurn(ctx, srv.URL, reused, "one-cancel", 3)
	// The handler may run before the start receipt reaches the controller.
	// Cancel an admitted, observed native invocation, not the opening handshake.
	wait(f.blocked)
	wait(cancelEvent)
	stop(context.Canceled)
	if out := <-pending; out.result == nil || !out.result.Interrupted || strings.Contains(out.events, "late result") {
		t.Fatalf("cancel lost or delivered stale result, missing result=%t err=%v", out.result == nil, out.err)
	}
	wait(f.cancelled)
	reused.Close()
	next := open("one")
	if next.WorkerGeneration() != a.WorkerGeneration() {
		t.Fatal("cancel replaced the Worker")
	}
	_, _, final := startHistoryTurn(ctx, srv.URL, next, "one-last", 4)
	checkHistoryTurn(t, <-final, "one")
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
		if bytes.Contains(data, []byte("synthetic-turn-")) {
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
	const scenario = `{"id":"history","turns":[{
		"id":"read","actions":[{"kind":"history","paginate":true,"expectRole":"user",
		"arguments":{"view":"messages","limit":50},"expect":["original-local-requirement"]}],
		"reply":"HISTORY_SUCCESS"
	}]}`
	spec := gateway.ScenarioSpec(t, root, t.TempDir(), "", scenario)(agent, "openai-chat-completions")
	if agent != "deepseek_harness" {
		spec.Env = matrixEnv(t, filepath.Join(root, "..", "scripts"), bin, agent, spec.Env["GRASP_MODEL_CONNECTION"])
	}
	h := mcp.NewTransport()
	caps := &grants.AgentCapabilities{Tools: []string{"get_history"}}
	var calls atomic.Int32
	inputs := h.ToolInputs()
	inputs.Conversation.GetHistory = history.GetHistory(h.RequireSession, func(_ context.Context, id string, _ message.ConversationHistoryRequest) (message.ConversationHistoryPage, error) {
		calls.Add(1)
		return message.ConversationHistoryPage{
			ConversationID: id, HistoryVersion: "snapshot",
			Messages: []message.ConversationHistoryMessage{{ID: "prior", Role: "user", Content: "original-local-requirement"}},
		}, nil
	})
	srv := serveHistory(t, h, inputs, caps)
	spec.PlatformTools = h.PlatformTools(caps)
	spec.ConfigHome, err = gateway.BuildConfigHome(gateway.ConfigHomeSpec{DeepSeekHarness: agent == "deepseek_harness", MCP: []gateway.MCPServerSpec{gateway.PlatformMCP()}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(spec.ConfigHome) }()
	config := runtime.MCPServersJSON([]gateway.MCPServerSpec{gateway.PlatformMCP()})
	client, err := sandbox.OpenChat(ctx, agent, spec, sandbox.WorkspaceDir, config, caps.Tools)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	run := gateway.WithExecution(gateway.WithWorkerGeneration(ctx, client.WorkerGeneration()), agent+"-read", 1)
	run = gateway.WithPlatformEndpoint(run, srv.URL+"/mcp/sessions/"+agent)
	var events bytes.Buffer
	result, err := client.StartTurn(gateway.WithPlatformToken(run, fixtureTurn(agent+"-read")), "[GRASP_MOCK run=history turn=read] Read the original requirement.", nil, func(raw json.RawMessage) { events.Write(raw) })
	if bytes.Contains(events.Bytes(), []byte("synthetic-turn-")) {
		t.Fatal("turn credential in native events")
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range result.ToolCalls {
		if strings.Contains(call.Title, "get_history") && call.Status == "completed" && calls.Load() == 1 && strings.Contains(result.VisibleText(), "HISTORY_SUCCESS") {
			return
		}
	}
	t.Fatalf("missing successful native history event or model verification, calls=%d tools=%d", calls.Load(), len(result.ToolCalls))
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
