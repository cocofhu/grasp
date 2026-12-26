package gateway

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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
	gateway := os.Getenv("GRASP_LIVE_RUNNER")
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
	assertReply := func(c *ACPClient, turn, want string) {
		reply, err := c.ChatStructured(WithExecution(ctx, turn, map[string]int64{"write": 1, "read": 1, "continued": 3}[turn]), "[GRASP_MOCK run=project turn="+turn+"] Check this workspace.", nil)
		if err != nil {
			t.Fatalf("send %s: %v", turn, err)
		}
		if !strings.Contains(reply.VisibleText(), want) {
			t.Fatalf("%s: %q", turn, reply.VisibleText())
		}
	}
	a := open("writer", spec("codex", "openai-responses"))
	reviewer := spec("opencode", "openai-chat-completions")
	b := open("reviewer", reviewer)
	assertReply(a, "write", "WRITE_SUCCESS")
	assertReply(b, "read", "READ_SUCCESS")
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
	observer := NewACPClient(sb.Host, sb.Port).WithPassword(sb.Password).WithChatID("reviewer")
	var history strings.Builder
	replayed, err := observer.ResumeTurn(WithExecution(ctx, "read", 2), "read", func(frame json.RawMessage) { history.Write(frame) })
	observer.Close()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(history.String(), "WRITE_SUCCESS") || !strings.Contains(replayed.VisibleText(), "READ_SUCCESS") {
		t.Fatal("cross-chat or missing history")
	}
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
	assertReply(b, "continued", "RESUME_SUCCESS")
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

func nativeTestSpec(t *testing.T, sandboxRoot, dir, gateway string) func(string, string) Spec {
	t.Helper()
	listen, target := "127.0.0.1", "127.0.0.1"
	if gateway != "" {
		listen, target = "0.0.0.0", "host.docker.internal"
	}
	script := filepath.Join(sandboxRoot, "..", "scripts", "mock-agent-model.mjs")
	scenario := filepath.Join(dir, "scenario.json")
	err := os.WriteFile(scenario, []byte(`{
		"id":"project",
		"turns":[
			{"id":"write","actions":[{"kind":"shell","command":"printf project-shared > checkpoint.txt; cat checkpoint.txt","expect":["project-shared"]}],"reply":"WRITE_SUCCESS"},
			{"id":"read","actions":[{"kind":"shell","command":"cat checkpoint.txt","expect":["project-shared"]}],"reply":"READ_SUCCESS"},
			{"id":"continued","assert":[{"source":"prior_context","contains":"READ_SUCCESS"}],"reply":"RESUME_SUCCESS"}
		]
	}`), 0600)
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
	cwd := filepath.Join(dir, "workspace")
	if err := os.Mkdir(cwd, 0700); err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("s", 32)
	gw, err := NewConfiguredGatewayClient(settings.SandboxConfig{Runners: []settings.RunnerConfig{{ID: "local", ControlURL: "http://127.0.0.1:1", APIKey: secret}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Close() })
	identity := link.Agent{Pool: "local", Instance: "native", Key: link.Issue(secret, "local", "native")}
	binding := identity.Binding()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != link.RuntimePath || r.Header.Get("Authorization") != "Bearer "+identity.Key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		gw.guests.Serve(w, r, binding)
	}))
	t.Cleanup(host.Close)
	addr, err := gw.bridge.listen("native", 0, binding, link.Target{Service: link.Session})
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
	runtime.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH"), "WORKSPACE_DIR=" + cwd, "GRASP_PROJECT_RUNTIME=1", "ACP_BRIDGE_PASSWORD=" + password, link.PoolEnv + "=" + identity.Pool, link.RuntimeInstanceEnv + "=" + identity.Instance, link.RuntimeKeyEnv + "=" + identity.Key, link.RuntimeServersEnv + "=" + host.URL}
	runtime.Stdout = os.Stderr
	startTestService(t, runtime)
	return &Sandbox{ID: qualifiedGatewayID("local", "native"), mgr: NewManager(gw, ManagerOptions{InstallationID: testInstallationID}), runtimeBinding: binding, WorkspaceDir: cwd, Host: "127.0.0.1", Port: address.Port, Password: password}
}

func liveRunner(t *testing.T) *GatewayClient {
	t.Helper()
	if os.Getenv("GRASP_LIVE_RUNNER") == "" {
		t.Skip("set GRASP_LIVE_RUNNER for a dedicated local pool")
	}
	gw, err := NewConfiguredGatewayClient(settings.SandboxConfig{Runners: []settings.RunnerConfig{{ID: "local", ControlURL: os.Getenv("GRASP_LIVE_RUNNER"), APIKeyEnv: "GRASP_RUNNER_SECRET"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Close() })
	parent := &http.Server{}
	t.Cleanup(func() { _ = parent.Shutdown(context.Background()) })
	if err := gw.ServeMachineTLS(parent, os.Getenv("GRASP_LINK_TLS_ADDR"), os.Getenv("GRASP_LINK_TLS_DIR")); err != nil {
		t.Fatal(err)
	}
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
	store := testBundles(t, name)
	listen := strings.TrimSpace(os.Getenv("GRASP_LIVE_INJECT_LISTEN"))
	if listen == "" {
		listen = "0.0.0.0:0"
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/sandbox-inject/", func(w http.ResponseWriter, r *http.Request) {
		BundleHandler{Store: store}.ServeHTTP(w, r, strings.TrimPrefix(r.URL.Path, "/sandbox-inject/"))
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	advertise := strings.TrimSpace(os.Getenv("GRASP_LIVE_INJECT_ADVERTISE"))
	if advertise == "" {
		advertise = fmt.Sprintf("http://host.docker.internal:%d", ln.Addr().(*net.TCPAddr).Port)
	}
	return ManagerOptions{
		InstallationID: testInstallationID, WorkspaceDir: "/root/workspace",
		Runtime: NewRuntimeBundle(bundle), InjectStore: store, InjectAdvertise: func() string { return advertise },
	}
}

func startRunnerProject(t *testing.T, ctx context.Context) *Sandbox {
	t.Helper()
	name := NewContainerName()
	m := NewManager(liveRunner(t), liveOptions(t, name))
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
