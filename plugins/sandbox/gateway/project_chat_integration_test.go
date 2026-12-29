package gateway

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

// TestProjectChatNative runs the real sandbox backend and two real coding CLIs
// against the repository's deterministic model endpoint. Run with
// GRASP_PROJECT_E2E=1 after installing Codex, OpenCode and Node. No vendor
// API keys, user configuration or external model requests are needed.
func TestProjectChatNative(t *testing.T) {
	if os.Getenv("GRASP_PROJECT_E2E") != "1" {
		t.Skip("set GRASP_PROJECT_E2E=1 for native CLI integration")
	}
	sandboxRoot, err := filepath.Abs("../../../sandbox-gateway/sandbox")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gateway := os.Getenv("GRASP_LIVE_GATEWAY")
	spec := nativeTestSpec(t, sandboxRoot, dir, gateway)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	var sb *Sandbox
	if gateway == "" {
		sb = startLocalProject(t, sandboxRoot, dir)
	} else {
		sb = startRunnerProject(t, ctx)
	}
	cwd := sb.WorkspaceDir
	if err := WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := sb.CloseChat(ctx, "never-opened"); err != nil {
		t.Fatalf("release empty chat: %v", err)
	}
	if _, err := GetChatModelSettings(ctx, sb.Host, sb.Port, sb.Password); err == nil {
		t.Fatal("project accepted an unbound model request")
	}
	open := func(id string, spec Spec) *ACPClient {
		c, err := sb.OpenChat(ctx, id, spec, cwd, nil, nil)
		if err != nil {
			t.Fatalf("open %s: %v", id, err)
		}
		t.Cleanup(c.Close)
		return c
	}
	a := open("writer", spec("codex", "openai-responses"))
	reviewer := spec("opencode", "openai-chat-completions")
	b := open("reviewer", reviewer)
	confirmWrite := assertNativeReply(t, ctx, a, "write", 1, "WRITE_SUCCESS")
	confirmWrite()
	// Leave delivery pending for the replacement controller below.
	_ = assertNativeReply(t, ctx, b, "read", 1, "READ_SUCCESS")
	sid := b.SessionID()
	if sid == "" || sid == a.SessionID() {
		t.Fatal("provider session ids must be independent")
	}
	a.Close()
	if err := sb.CloseChat(ctx, "writer"); err != nil {
		t.Fatal(err)
	}
	if _, err := GetChatModelSettings(WithChatID(ctx, "writer"), sb.Host, sb.Port, sb.Password); err == nil {
		t.Fatal("closed session reachable")
	}
	if _, err := GetChatModelSettings(WithChatID(ctx, "reviewer"), sb.Host, sb.Port, sb.Password); err != nil {
		t.Fatal(err)
	}
	observer := sb.ACP().WithChatID("reviewer")
	var history strings.Builder
	readCtx := WithExecution(WithWorkerGeneration(ctx, b.WorkerGeneration()), "read", 2)
	var replay []json.RawMessage
	replayed, err := observer.ResumeTurn(readCtx, "read", func(frame json.RawMessage) {
		history.Write(frame)
		replay = append(replay, slices.Clone(frame))
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(history.String(), "WRITE_SUCCESS") || !strings.Contains(replayed.VisibleText(), "READ_SUCCESS") {
		t.Fatal("cross-chat or missing history")
	}
	confirmNativeReply(t, readCtx, observer, "read", replay)
	observer.Close()
	b.Close()
	b = open("reviewer", reviewer)
	if b.SessionID() != sid {
		t.Fatal("reconnect discarded the native session")
	}
	b.Close()
	if err := sb.CloseChat(ctx, "reviewer"); err != nil {
		t.Fatal(err)
	}
	b = open("reviewer", reviewer)
	if b.SessionID() != sid {
		t.Fatal("worker restart discarded the native session")
	}
	confirmContinued := assertNativeReply(t, ctx, b, "continued", 3, "RESUME_SUCCESS")
	if state, err := sb.ProbeActivity(ctx); err != nil || !state.Model {
		t.Fatalf("unconfirmed reply must block idle recovery: %+v, err=%v", state, err)
	}
	confirmContinued()
	if gateway == "" {
		checkLocalActivity(t, sb, false)
		job := exec.Command("sleep", "10")
		job.Dir = cwd
		startTestService(t, job)
		checkLocalActivity(t, sb, true)
		return
	}
	checkRunnerActivity(t, ctx, sb)
}

// assertNativeReply returns the receipt so the test controls when delivery is confirmed.
func assertNativeReply(t *testing.T, ctx context.Context, c *ACPClient, turn string, epoch int64, want string) func() {
	t.Helper()
	turnCtx := WithExecution(WithWorkerGeneration(ctx, c.WorkerGeneration()), turn, epoch)
	var frames []json.RawMessage
	reply, err := c.StartTurn(turnCtx, "[GRASP_MOCK run=project turn="+turn+"] Check this workspace.", nil, func(raw json.RawMessage) {
		frames = append(frames, slices.Clone(raw))
	})
	if err != nil {
		t.Fatalf("send %s: %v", turn, err)
	}
	if !strings.Contains(reply.VisibleText(), want) {
		t.Fatalf("%s: %q", turn, reply.VisibleText())
	}
	return func() {
		t.Helper()
		confirmNativeReply(t, turnCtx, c, turn, frames)
	}
}

func confirmNativeReply(t *testing.T, turnCtx context.Context, c *ACPClient, turn string, frames []json.RawMessage) {
	t.Helper()
	position := FinalPosition(turn, frames)
	if position == 0 {
		t.Fatalf("%s: missing completion event", turn)
	}
	if err := c.ConfirmTurn(turnCtx, "reply:"+turn, position); err != nil {
		t.Fatalf("confirm %s: %v", turn, err)
	}
}

func nativeTestSpec(t *testing.T, sandboxRoot, dir, gateway string) func(string, string) Spec {
	t.Helper()
	return ScenarioSpec(t, sandboxRoot, dir, gateway, `{
		"id":"project",
		"turns":[
			{"id":"write","actions":[{"kind":"shell","command":"printf project-shared > checkpoint.txt; cat checkpoint.txt","expect":["project-shared"]}],"reply":"WRITE_SUCCESS"},
			{"id":"read","actions":[{"kind":"shell","command":"cat checkpoint.txt","expect":["project-shared"]}],"reply":"READ_SUCCESS"},
			{"id":"continued","assert":[{"source":"prior_context","contains":"READ_SUCCESS"}],"reply":"RESUME_SUCCESS"}
		]
	}`)
}

// ScenarioSpec starts the local assertion model for native integration tests.
func ScenarioSpec(t *testing.T, sandboxRoot, dir, gateway, data string) func(string, string) Spec {
	t.Helper()
	listen, target := "127.0.0.1", "127.0.0.1"
	if gateway != "" {
		listen, target = "0.0.0.0", "host.docker.internal"
	}
	script := filepath.Join(sandboxRoot, "..", "scripts", "mock-agent-model.mjs")
	scenario := filepath.Join(dir, "scenario.json")
	err := os.WriteFile(scenario, []byte(data), 0600)
	if err != nil {
		t.Fatal(err)
	}
	model := exec.Command("node", script, "--scenario-file", scenario, "--listen", listen)
	model.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH")}
	out, err := model.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	startTestService(t, model)
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "MOCK_AGENT_PORT=")))
	if err != nil {
		t.Fatal(err)
	}
	return func(agent, protocol string) Spec {
		cfg := fmt.Sprintf(`{"connectionId":"%s","providerId":"local","protocol":"%s","baseUrl":"http://%s:%d/v1","auth":{"scheme":"bearer"},"models":[{"id":"gpt-5","capabilities":{"toolCalls":true}},{"id":"gpt-5-mini"}],"selectedModelId":"gpt-5"}`, agent, protocol, target, port)
		return Spec{Env: map[string]string{
			"GRASP_MODEL_CONNECTION": cfg, "AGENT_PROVIDER": agent,
			"GRASP_MODEL_API_KEY": "local-test-only-" + agent, "ACP_BRIDGE_MODEL": "gpt-5",
			"OPENCODE_DISABLE_MODELS_FETCH": "true", "OPENCODE_DISABLE_AUTOUPDATE": "true",
		}}
	}
}

func startLocalProject(t *testing.T, sandboxRoot, dir string) *Sandbox {
	t.Helper()
	binary := filepath.Join(dir, "backend")
	build := exec.Command("go", "build", "-o", binary, "./cmd/backend")
	build.Dir = sandboxRoot
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build runtime: %s: %v", out, err)
	}
	return LaunchLocalProject(t, sandboxRoot, dir, binary)
}

// LaunchLocalProject runs a local binary through the test Gateway and private link.
func LaunchLocalProject(t *testing.T, sandboxRoot, dir, binary string) *Sandbox {
	t.Helper()
	cwd := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(cwd, 0700); err != nil {
		t.Fatal(err)
	}
	gw, control := testPool(t, "local")
	identity := link.Agent{Generation: "launch", Pool: "local", Instance: "native", Key: link.Issue(gw.apiKey, "local", "native")}
	binding := identity.Binding()
	control.Config.Handler = http.NotFoundHandler()
	pool := startTestGateway(t, control, gw.apiKey, func() *link.Agent { return &identity })
	gw.bridge.observe(gw.bridge.begin(), identity.Instance, binding)
	addr, err := gw.bridge.listenSession("native", binding)
	if err != nil {
		t.Fatal(err)
	}
	address, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	const password = "test-project-password"
	runtime := exec.Command(binary, "-web", filepath.Join(sandboxRoot, "web"), "-gin-mode", "release")
	runtime.Dir = cwd
	runtime.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH"), "WORKSPACE_DIR=" + cwd, "GRASP_PROJECT_RUNTIME=1", "ACP_BRIDGE_PASSWORD=" + password, link.PoolEnv + "=" + identity.Pool, link.InstanceEnv + "=" + identity.Instance, link.RunnerKeyEnv + "=" + identity.Key, link.GenerationEnv + "=" + identity.Generation, link.RunnerCAEnv + "=" + pool.ca, link.GatewayEnv + "=" + pool.endpoint}
	runtime.Stdout = os.Stderr
	startTestService(t, runtime)
	return &Sandbox{ID: qualifiedGatewayID("local", "native"), mgr: NewManager(gw, ManagerOptions{InstallationID: testInstallationID}), runtimeBinding: binding, WorkspaceDir: cwd, Host: "127.0.0.1", Port: address.Port, Password: password}
}

func liveGateway(t *testing.T) *GatewayClient {
	t.Helper()
	if os.Getenv("GRASP_LIVE_GATEWAY") == "" {
		t.Skip("set GRASP_LIVE_GATEWAY for a dedicated local pool")
	}
	return liveGatewayAt(t, os.Getenv("GRASP_LIVE_GATEWAY"))
}

func liveGatewayAt(t *testing.T, endpoint string) *GatewayClient {
	t.Helper()
	pool := os.Getenv("GRASP_LIVE_POOL")
	if pool == "" {
		pool = "local"
	}
	gw, err := NewConfiguredGatewayClient(settings.SandboxConfig{Pools: []settings.PoolConfig{{ID: pool, ControlURL: endpoint, APIKeyEnv: "GRASP_GATEWAY_SECRET"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Close() })
	ctxReady, cancelReady := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancelReady()
	if err := gw.WaitTransportReady(ctxReady); err != nil {
		t.Fatal(err)
	}
	return gw
}

func liveOptions(t *testing.T, name string) ManagerOptions {
	t.Helper()
	bundle := os.Getenv("GRASP_RUNTIME_BUNDLE")
	if bundle == "" {
		t.Fatal("GRASP_RUNTIME_BUNDLE must point to the built sandbox-runtime.tgz")
	}
	store := liveBundles(t, name)
	listen := strings.TrimSpace(os.Getenv("GRASP_LIVE_INJECT_LISTEN"))
	if listen == "" {
		t.Fatal("GRASP_LIVE_INJECT_LISTEN must match the test Gateway bootstrap source")
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: BundleHandler{Store: store}, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ManagerOptions{
		InstallationID: testInstallationID, WorkspaceDir: "/root/workspace",
		Runtime: NewRuntimeBundle(bundle), InjectStore: store,
	}
}

func startRunnerProject(t *testing.T, ctx context.Context) *Sandbox {
	t.Helper()
	name := NewContainerName()
	m := NewManager(liveGateway(t), liveOptions(t, name))
	env := map[string]string{"SKIP_INNER_DOCKER": "1"}
	ApplyPasswords(env, rand.Text())
	sb, err := m.Create(ctx, Spec{Name: name, Env: env, Resources: &GWResources{CPUCores: 2, MemoryMB: 4096, DiskGi: 25}}.ForProject())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sb.Destroy(context.Background()) })
	t.Logf("created isolated Runner sandbox %s", sb.ID)
	return sb
}

func checkLocalActivity(t *testing.T, sb *Sandbox, want bool) {
	t.Helper()
	state, err := sb.ProbeActivity(t.Context())
	if err != nil || state.Model || state.Background != want {
		t.Fatalf("activity=%+v, want background=%v and no model, err=%v", state, want, err)
	}
}

func checkRunnerActivity(t *testing.T, ctx context.Context, sb *Sandbox) {
	t.Helper()
	assertBusy := func(want bool) {
		t.Helper()
		var err error
		var busy bool
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
			busy, err = sb.RuntimeActivity(ctx)
			if err == nil && busy == want {
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
		procs, _ := sb.ExecScript(ctx, 5*time.Second, "bash", `for p in /proc/[0-9]*; do
			case "$(readlink "$p/cwd")" in /root/workspace*) cat "$p/stat" | cut -d' ' -f1-7 ;; esac
		done`)
		t.Fatalf("activity=%v err=%v workspace jobs=%s", busy, err, procs)
	}
	assertBusy(false)
	if _, err := sb.ExecScript(ctx, 5*time.Second, "bash", `cd /root/workspace && { nohup sleep 4 </dev/null >/dev/null 2>&1 & }`); err != nil {
		t.Fatal(err)
	}
	assertBusy(true)
	assertBusy(false)
}

func startTestService(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		timer := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
		defer timer.Stop()
		_ = cmd.Wait()
	})
}
