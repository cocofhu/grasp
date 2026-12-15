package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/mcp/mcptest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/textutil"

	"github.com/gorilla/websocket"
)

func TestConcurrentRunSessionsKeepOwnLanguage(t *testing.T) {
	p := &acpProvider{}
	sb := &sandbox.Sandbox{WorkspaceDir: "/work"}
	frames := []json.RawMessage{json.RawMessage(`{"type":"prompt_done","stopReason":"stuck"}`)}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, language := range lang.Supported {
		wg.Go(func() {
			<-start
			for range 8 {
				client := p.runSession(sb, NodeReq{Language: language})
				res, _ := client.ReplayTurn(frames)
				if res.ErrorText != prompts.Text(language, prompts.TurnAgentIdle, nil) {
					t.Errorf("session language %q: %q", language, res.ErrorText)
				}
			}
		})
	}
	close(start)
	wg.Wait()
}

func TestPureHelpers(t *testing.T) {
	if got := gitRepoScheme("https://github.com/o/r.git"); got != "https" {
		t.Errorf("gitRepoScheme https = %q", got)
	}
	if got := gitRepoScheme("git@github.com:o/r.git"); got != "ssh" {
		t.Errorf("gitRepoScheme scp = %q", got)
	}
	if got := gitRepoScheme("ssh://git@gitlab.com/o/r.git"); got != "ssh" {
		t.Errorf("gitRepoScheme ssh:// = %q", got)
	}
	if got := str2(nil); got != "" {
		t.Errorf("str2(nil) = %q", got)
	}
	if got := str2(42); got != "42" {
		t.Errorf("str2(int) = %q", got)
	}
	if got := firstLine("a\nb"); got != "a" {
		t.Errorf("firstLine = %q", got)
	}
	if got := textutil.TruncateBytes("abcdef", 3, "…(truncated)"); got != "abc…(truncated)" {
		t.Errorf("TruncateBytes = %q", got)
	}
	if _, ok := toInt("nope"); ok {
		t.Error("toInt(string) should be false")
	}
	if n, ok := toInt(float64(7)); !ok || n != 7 {
		t.Errorf("toInt(float64) = %d,%v", n, ok)
	}
	if got := shellArg("a'b"); got != `'a'\''b'` {
		t.Errorf("shellArg = %q", got)
	}
}

func TestArtifactOwnedByNode(t *testing.T) {
	store := newMemStore()
	host := mcp.NewHost(store)
	tok := mcptest.Grant(host, "r")
	t.Cleanup(func() { mcptest.End(host, "r") })

	if artifactOwnedByNode(host, "r", tok, "n", mcp.PlanArtifactName) {
		t.Fatal("missing artifact must not be owned")
	}
	if _, err := host.WriteArtifact("r", tok, "upstream", mcp.PlanArtifactName, `{"goals":[]}`, "json"); err != nil {
		t.Fatal(err)
	}
	if artifactOwnedByNode(host, "r", tok, "n", mcp.PlanArtifactName) {
		t.Fatal("upstream writer must not satisfy current node")
	}
	if !artifactOwnedByNode(host, "r", tok, "upstream", mcp.PlanArtifactName) {
		t.Fatal("actual writer should own the artifact")
	}
	if _, err := host.WriteArtifact("r", tok, "n", mcp.PlanArtifactName, `{"goals":[{"title":"G"}]}`, "json"); err != nil {
		t.Fatal(err)
	}
	if !artifactOwnedByNode(host, "r", tok, "n", mcp.PlanArtifactName) {
		t.Fatal("rewrite by current node should own the artifact")
	}
	if artifactOwnedByNode(host, "r", "bad-token", "n", mcp.PlanArtifactName) {
		t.Fatal("unauthorized token must not report ownership")
	}
}

func TestSubstHelpers(t *testing.T) {
	vars := map[string]string{"A": "x", "B": "y"}
	if got := SubstVars("${A}-${B}", vars); got != "x-y" {
		t.Errorf("SubstVars = %q", got)
	}
	if got := SubstMap(map[string]string{"k": "${A}"}, vars); got["k"] != "x" {
		t.Errorf("SubstMap = %v", got)
	}
	if got := SubstSlice([]string{"${B}"}, vars); got[0] != "y" {
		t.Errorf("SubstSlice = %v", got)
	}
	if SubstMap(nil, vars) != nil || SubstSlice(nil, vars) != nil {
		t.Error("nil inputs should return nil")
	}
}

func TestBuildAgentPromptPerType(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	p := newACPProvider(host, Options{}).(*acpProvider)
	for _, nt := range []string{"plan", "implement", "react", "research", "test", "review", "agent"} {
		req := NodeReq{NodeType: nt, Config: map[string]any{"prompt": "P", "produces": "out.md"}}
		got := p.buildAgentPrompt(req, []string{"up.md"}, nil)
		if !strings.Contains(got, "P") {
			t.Errorf("%s: prompt body missing", nt)
		}
		if !strings.Contains(got, "up.md") {
			t.Errorf("%s: upstream seed missing", nt)
		}
	}
}

func TestBuildAgentPromptOmitsFeedbackLedger(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	p := newACPProvider(host, Options{}).(*acpProvider)
	got := p.buildAgentPrompt(NodeReq{
		RunID: "r1", NodeID: "impl", NodeType: "agent", Caps: testImplementCaps,
		Config: map[string]any{"prompt": "P"},
	}, nil, nil)
	if strings.Contains(got, "历史人工反馈") || strings.Contains(got, "feedback_index.json") || strings.Contains(got, "feedback.") {
		t.Fatalf("startup prompt must not cite the feedback ledger:\n%s", got)
	}
}

func TestProviderWiringAndAbort(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	p := NewProvider(host, Options{InstallationID: testInstallationID})
	if p.Name() != "registry" {
		t.Errorf("Name = %q", p.Name())
	}
	reg := p.(*ProviderRegistry)
	cp := reg.providers[clicatalog.BackendCursor].(*acpProvider)
	cp.SetEventSink(func(string, string, []models.AcpEvent, bool) {})
	cp.SetSandboxRegistry(&countingRegistry{})

	// AbortRun tears down a live session (fake sandbox, nil mgr => Destroy no-op).
	key := "runX|nodeY"
	cp.mu.Lock()
	cp.sessions[key] = &reactSession{sb: &sandbox.Sandbox{Name: "fake"}}
	cp.mu.Unlock()
	reg.AbortRun("runX")
	cp.mu.Lock()
	_, still := cp.sessions[key]
	cp.mu.Unlock()
	if still {
		t.Error("AbortRun should remove the session")
	}
}

// TestAbortRunRetiresWhenPreviewKeepalivePID ensures Cancel of the production
// agent turn consults PreviewKeepalivePID and retires (keeps container)
// instead of Destroy — so setsid-detached preview survives session end.
func TestAbortRunRetiresWhenPreviewKeepalivePID(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	host.PutPreviewPortForTest("runKeep", "nodeP", 8080, "web")
	if host.PreviewKeepalivePID("runKeep", "nodeP") == 0 {
		t.Fatal("PutPreviewPortForTest must register keepalive pid for whitelist")
	}

	cp := newACPProvider(host, Options{}).(*acpProvider)
	reg := &retiringRegistry{}
	cp.registry = reg

	key := "runKeep|nodeP"
	sb := &sandbox.Sandbox{Name: "preview-sb"}
	cp.mu.Lock()
	cp.inflightACP[key] = nil
	cp.live[key] = liveNodeSandbox{sb: sb}
	cp.mu.Unlock()

	cp.AbortRun("runKeep")

	cp.mu.Lock()
	_, stillACP := cp.inflightACP[key]
	_, stillLive := cp.live[key]
	cp.mu.Unlock()
	if stillACP || stillLive {
		t.Fatal("AbortRun should clear inflight agent maps")
	}
	reg.mu.Lock()
	retired := reg.retired
	reg.mu.Unlock()
	if retired != 1 {
		t.Fatalf("expected retireRunSandbox (keep preview container), retired=%d", retired)
	}
}

func TestLiveNodeEvents(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	p := newACPProvider(host, Options{}).(*acpProvider)
	// Not live => ok=false, err=nil (fall back to snapshot).
	if _, ok, err := p.LiveNodeEvents(context.Background(), "r", "n"); ok || err != nil {
		t.Errorf("expected ok=false err=nil when node not live, got ok=%v err=%v", ok, err)
	}
	// Live but its /api/events is unreachable (dead port) => ok=false with error
	// so callers can surface a rehydrate failure (not a fake empty live page).
	p.registerLive(NodeReq{RunID: "r", NodeID: "n"}, &sandbox.Sandbox{Host: "127.0.0.1", Port: 1}, nil)
	if _, ok, err := p.LiveNodeEvents(context.Background(), "r", "n"); ok || err == nil {
		t.Errorf("expected ok=false with err when event log fetch fails, got ok=%v err=%v", ok, err)
	}
	if _, _, more, ok, err := p.LiveNodeEventsPage(context.Background(), "r", "n", "", 10); ok || more || err == nil {
		t.Errorf("expected page ok=false with err on fetch failure, got ok=%v more=%v err=%v", ok, more, err)
	}
}

// TestLiveNodeEventsPageSuccessPath confirms sticky/same-process REST re-read:
// when the live sandbox bridge answers, LiveNodeEventsPage returns ok=true with
// the timeline (supports the ~2s refresh recovery SLA under single-instance).
func TestLiveNodeEventsPageSuccessPath(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveTestBridgeLogin(w, r) {
			return
		}
		if r.URL.Path != "/ws" {
			http.NotFound(w, r)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var m map[string]any
		if json.Unmarshal(msg, &m) != nil || fmt.Sprint(m["op"]) != "connect" {
			return
		}
		frame, _ := json.Marshal(map[string]any{
			"type": "session_update",
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       map[string]any{"text": "hello-rehydrate"},
			},
		})
		_ = conn.WriteJSON(map[string]any{
			"op": "connected", "sessionId": "s1",
			"eventLog":   []json.RawMessage{frame},
			"totalTurns": 1,
		})
	}))
	t.Cleanup(srv.Close)
	host, port := "127.0.0.1", srv.Listener.Addr().(*net.TCPAddr).Port

	p := newACPProvider(mcp.NewHost(newMemStore()), Options{}).(*acpProvider)
	p.registerLive(NodeReq{RunID: "run1", NodeID: "node1"}, &sandbox.Sandbox{Host: host, Port: port, Password: testBridgePassword}, nil)

	ev, next, more, ok, err := p.LiveNodeEventsPage(context.Background(), "run1", "node1", "", 20)
	if err != nil || !ok {
		t.Fatalf("expected live page ok, got ok=%v next=%q more=%v err=%v", ok, next, more, err)
	}
	if more {
		t.Fatalf("expected hasMore=false, got true")
	}
	if len(ev) == 0 {
		t.Fatal("expected re-read events from live bridge")
	}
	found := false
	for _, e := range ev {
		if strings.Contains(e.Text, "hello-rehydrate") || strings.Contains(e.Title, "hello-rehydrate") {
			found = true
		}
	}
	if !found {
		t.Fatalf("re-read events missing payload: %+v", ev)
	}
}

// TestLiveNodeEventsPageSnapshotFirst confirms platform timeline snapshots are
// returned even when the live bridge is unreachable (cold dial is fallback).
func TestLiveNodeEventsPageSnapshotFirst(t *testing.T) {
	p := newACPProvider(mcp.NewHost(newMemStore()), Options{}).(*acpProvider)
	p.registerLive(NodeReq{RunID: "run1", NodeID: "node1"}, &sandbox.Sandbox{Host: "127.0.0.1", Port: 1}, nil)
	p.timeline.upsert("run1", "node1", []models.AcpEvent{{T: 1, Kind: "message", Text: "from-snapshot"}})

	ev, _, more, ok, err := p.LiveNodeEventsPage(context.Background(), "run1", "node1", "", 20)
	if err != nil || !ok {
		t.Fatalf("snapshot page want ok err=nil, got ok=%v err=%v", ok, err)
	}
	if more || len(ev) != 1 || ev[0].Text != "from-snapshot" {
		t.Fatalf("unexpected snapshot page: more=%v ev=%+v", more, ev)
	}
}

// writeAgent writes a local runtime fixture so agentConfig/resolvedMCPSpecs/etc.
// have something to read. Inheritance tests write their switches explicitly.
func writeAgent(t *testing.T, profile, agentJSON string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, profile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(agentJSON), &cfg); err != nil {
		t.Fatal(err)
	}
	if _, exists := cfg["modelBinding"]; !exists {
		cfg["modelBinding"] = map[string]string{"kind": "configuration", "configurationId": "test-model"}
	}
	if _, exists := cfg["inheritModel"]; !exists {
		cfg["inheritModel"] = false
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestAgentConfigAndMCP(t *testing.T) {
	root := writeAgent(t, "dev", `{"mcp":[{"name":"grasp-tool","url":"${GRASP_ARTIFACT_URL}","headers":{"Authorization":"Bearer ${GRASP_ARTIFACT_TOKEN}"}}],"env":{"GITLAB_TOKEN":"agent-tok"}}`)
	host := mcp.NewHost(newMemStore())
	p := newACPProvider(host, Options{
		ProfilesRoot: root, MCPEndpoint: "http://host.docker.internal:9099",
		GitCredential: func(string) (GitCredentialValue, bool) {
			return GitCredentialValue{EnvKey: "GITLAB_TOKEN", Secret: "cred-tok", Host: "https://gitlab.com"}, true
		},
		Project: func(id string) (name, email, credentialID string, ok bool) {
			return "", "", "gl", id == "p"
		},
	}).(*acpProvider)
	req := NodeReq{RunID: "run9", NodeID: "n", Token: "tkn", NodeType: "agent", Caps: testPlainCaps,
		Config: map[string]any{"agent_profile": "dev"}, Repos: []models.SessionRepo{{ProjectID: "p", RepoDirName: "p", RepoURL: "https://gitlab.com/g/p.git"}}}

	cfg := p.agentConfig("dev")
	if len(cfg.MCP) != 1 {
		t.Fatalf("agentConfig MCP = %d", len(cfg.MCP))
	}
	specs := p.resolvedMCPSpecs(req)
	if len(specs) != 1 || !strings.Contains(specs[0].URL, "9099") {
		t.Errorf("resolvedMCPSpecs = %+v", specs)
	}
	if raw := p.mcpServers(req); len(raw) == 0 {
		t.Error("mcpServers should be non-empty when grasp-tool present")
	}
	if wd := p.workDir("dev"); wd != "" { // no cursor/ dir exists
		t.Errorf("workDir = %q, want empty", wd)
	}
	// spec + buildCursorHome exercise the filesystem layout builder.
	sp, err := p.spec(req)
	if err != nil {
		t.Fatalf("spec: %v", err)
	}
	if sp.Env["GITLAB_URL"] != "" || len(sp.GitCredentials) != 1 {
		t.Error("Git authorization must use the repository's file catalog, not global environment")
	}
	removeHome(sp.ConfigHome)
}

func TestMCPServersJSONWrapsBrowserMCP(t *testing.T) {
	raw := MCPServersJSON([]sandbox.MCPServerSpec{{Name: "chrome-devtools", Command: "chrome-devtools-mcp", Args: []string{"--browser-url=http://127.0.0.1:9222"}}})
	var servers []struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	if err := json.Unmarshal(raw, &servers); err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0].Command != "/bin/sh" || len(servers[0].Args) != 5 || servers[0].Args[3] != "chrome-devtools-mcp" || servers[0].Args[4] != "--browser-url=http://127.0.0.1:9222" {
		t.Fatalf("servers = %+v", servers)
	}
}

func TestSpecDoesNotDeriveGitLabURLFromGitHubRepo(t *testing.T) {
	root := writeAgent(t, "dev", `{"env":{"GITHUB_TOKEN":"gh","GITLAB_TOKEN":"gl","GRASP_CURSOR_API_KEY":"test-key"}}`)
	host := mcp.NewHost(newMemStore())
	p := newACPProvider(host, Options{ProfilesRoot: root}).(*acpProvider)
	req := NodeReq{RunID: "run-gh", NodeID: "n", Token: "tkn", NodeType: "agent", Caps: testPlainCaps,
		Config: map[string]any{"agent_profile": "dev"}, Repos: []models.SessionRepo{{RepoDirName: "app", RepoURL: "https://github.com/acme/app.git"}}}

	sp, err := p.spec(req)
	if err != nil {
		t.Fatalf("spec: %v", err)
	}
	if got := sp.Env["GITLAB_URL"]; got != "" {
		t.Errorf("GITLAB_URL should not be derived from a GitHub repo, got %q", got)
	}
	removeHome(sp.ConfigHome)
}

func TestWorkspaceWorkDirSrc(t *testing.T) {
	root := t.TempDir()
	profile := "dev"
	agentDir := filepath.Join(root, profile)
	workDir := filepath.Join(agentDir, "workspace")
	if err := os.MkdirAll(filepath.Join(workDir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "rules", "custom.md"), []byte("custom rule"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "agent.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}

	host := mcp.NewHost(newMemStore())
	p := newACPProvider(host, Options{ProfilesRoot: root}).(*acpProvider)
	req := NodeReq{NodeID: "n", Config: map[string]any{"agent_profile": profile}}

	if wd := p.workDir(profile); wd != workDir {
		t.Fatalf("workDir = %q, want %q", wd, workDir)
	}

	home, err := p.buildConfigHome(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer removeHome(home)
	if home == "" {
		t.Fatal("buildConfigHome returned empty home")
	}
	if b, err := os.ReadFile(filepath.Join(home, "rules", "custom.md")); err != nil || string(b) != "custom rule" {
		t.Fatalf("workspace rules not copied to config home: err=%v b=%q", err, b)
	}
}

func TestWorkflowConfigHomeImportsAgentsMD(t *testing.T) {
	root := t.TempDir()
	workDir := filepath.Join(root, "dev", "workspace")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# Role\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dev", "agent.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for backend, memory := range map[clicatalog.Backend]string{
		clicatalog.BackendClaudeCode: "CLAUDE.md",
		clicatalog.BackendCodeBuddy:  "CODEBUDDY.md",
		clicatalog.BackendCursor:     "",
	} {
		t.Run(string(backend), func(t *testing.T) {
			p := newBaseACPProvider(mcp.NewHost(newMemStore()), withTestProviderDefaults(Options{ProfilesRoot: root}), backend).(*acpProvider)
			home, err := p.buildConfigHome(NodeReq{NodeID: "n", Config: map[string]any{"agent_profile": "dev"}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer removeHome(home)
			for _, name := range []string{"CLAUDE.md", "CODEBUDDY.md"} {
				b, err := os.ReadFile(filepath.Join(home, name))
				switch {
				case name == memory && (err != nil || string(b) != "@AGENTS.md\n"):
					t.Fatalf("%s = %q, %v; want the AGENTS.md import", name, b, err)
				case name != memory && !os.IsNotExist(err):
					t.Fatalf("%s written for %s: %q, %v", name, backend, b, err)
				}
			}
		})
	}
}

func TestUpstreamArtifacts(t *testing.T) {
	store := newMemStore()
	host := mcp.NewHost(store)
	tok := mcptest.Grant(host, "r")
	defer mcptest.End(host, "r")
	host.WriteArtifact("r", tok, "n", "a.md", "x", "markdown")
	p := newACPProvider(host, Options{}).(*acpProvider)
	names := p.upstreamArtifacts(NodeReq{RunID: "r", Token: tok})
	if len(names) != 1 || names[0] != "a.md" {
		t.Errorf("upstreamArtifacts = %v", names)
	}
}

// --- docker-stubbed sandbox paths -----------------------------------------

// execHookBody joins SSH argv with ExecScript stdin so tests can match
// script content after the safeCmd migration (command is only `bash -s`).
func execHookBody(command string, stdin io.Reader) string {
	if stdin == nil {
		return command
	}
	b, _ := io.ReadAll(stdin)
	if len(b) == 0 {
		return command
	}
	return command + "\n" + string(b)
}

func TestCaptureChanges(t *testing.T) {
	// The change report is now computed over SSH (git run in-sandbox): the exec
	// hook returns the tab-separated records sandbox.GitChanges parses. The
	// workspace root is reported as a git repo → single-repo (vcs:"git") mode.
	restore := sandbox.SetExecHook(func(_ context.Context, _ string, _ int, _ string, _ io.Reader) ([]byte, error) {
		return []byte(strings.Join([]string{
			"VCS\tgit",
			"HEAD\tdeadbeef",
			"BRANCH\tfeat",
			"BASEBRANCH\tmain",
			"BASE\tcafebabe",
			"DIRTY\t0",
			"PUSHED\t1",
			"REMOTESHA\tdeadbeef",
			"UNPUSHED\t0",
			"AHEAD\t1",
			"COMMIT\tdeadbeef\tAlice\t2024-01-01T00:00:00Z\tinit",
			"NUM\t1\t0\ta.go",
			"NAME\tM\ta.go",
		}, "\n")), nil
	})
	defer restore()

	host := mcp.NewHost(newMemStore())
	p := newACPProvider(host, Options{}).(*acpProvider)
	sb := &sandbox.Sandbox{Name: "sb", Host: "127.0.0.1", Port: 1, WorkspaceDir: "/root/workspace"}
	out := map[string]any{}
	git := p.captureChanges(context.Background(), sb, NodeReq{
		Repos: []models.SessionRepo{{RepoDirName: "app", RepoURL: "https://h/app.git"}},
	}, out)
	if git == nil || git.Branch != "feat" || !git.Pushed {
		t.Fatalf("captureChanges git = %+v", git)
	}
	if out["branch"] != "feat" || out["pushed"] != true {
		t.Errorf("captureChanges out = %+v", out)
	}
	if out["branches"] != `{"app":"feat"}` {
		t.Errorf("captureChanges branches = %v", out["branches"])
	}
}

// TestRunAgentImplementNode drives the implement path (ensurePlanComplete +
// ensureStructured + ensurePushed) via the fake bridge; no plan artifact means
// plan enforcement is a no-op, and the structured result is written up front.
func TestRunAgentImplementNode(t *testing.T) {
	restore := sandbox.SetExecHook(func(context.Context, string, int, string, io.Reader) ([]byte, error) {
		return []byte(""), nil // ensurePushed git script -> harmless
	})
	defer restore()

	store := newMemStore()
	host := mcp.NewHost(store)
	runID, nodeID := "impl-run", "impl-node"
	tok := mcptest.Grant(host, runID)
	t.Cleanup(func() { mcptest.End(host, runID) })
	mgr := newFakeManager(t, host, runID, nodeID, tok, func(int) chatFunc {
		return func(int) turnAction {
			return turnAction{narration: "implemented", produces: map[string]string{
				mcp.ImplementationResultArtifactName: `{"summary":"done"}`}}
		}
	})
	p, _ := newTestProvider(t, host, testOpts(), mgr)
	req := reqWithProfile(NodeReq{RunID: runID, NodeID: nodeID, NodeType: "agent", Caps: testImplementCaps, Token: tok,
		Config: map[string]any{"prompt": "build"}, Vars: map[string]any{}})
	res, err := p.RunAgent(context.Background(), req)
	if err != nil {
		t.Fatalf("implement RunAgent: %v", err)
	}
	if res.OutputMd == "" {
		t.Error("expected narration")
	}
	if _, ok := store.Get(runID, mcp.ImplementationResultArtifactName); !ok {
		t.Error("implementation_result not stored")
	}
}

func TestDebugFetchPage(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Logf("path=%s", r.URL.Path)
		if serveTestBridgeLogin(w, r) {
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Logf("upgrade err: %v", err)
			return
		}
		defer conn.Close()
		_, msg, err := conn.ReadMessage()
		t.Logf("read: %s err=%v", msg, err)
		frame, _ := json.Marshal(map[string]any{
			"type": "session_update",
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       map[string]any{"text": "hello-rehydrate"},
			},
		})
		payload := map[string]any{
			"op": "connected", "sessionId": "s1",
			"eventLog":   []json.RawMessage{frame},
			"totalTurns": 1,
		}
		err = conn.WriteJSON(payload)
		t.Logf("write err=%v frame=%s", err, frame)
	}))
	t.Cleanup(srv.Close)
	host, port := "127.0.0.1", srv.Listener.Addr().(*net.TCPAddr).Port
	t.Logf("host=%s port=%d", host, port)
	page, err := sandbox.FetchEventLogPageWithPassword(context.Background(), host, port, "", 20, testBridgePassword)
	t.Logf("page=%+v err=%v", page, err)
	if page != nil {
		ev := sandbox.AggregateFrames(lang.ZH, page.Events)
		t.Logf("events=%+v", ev)
	}
}

func TestMergePromptImages(t *testing.T) {
	a := []models.PromptImage{{Name: "a.png"}, {Name: "a2.png"}}
	b := []models.PromptImage{{Name: "b.png"}, {Name: "b2.png"}}

	t.Run("both_nonempty_order_and_len", func(t *testing.T) {
		got := mergePromptImages(a, b)
		if len(got) != 4 {
			t.Fatalf("len = %d, want 4", len(got))
		}
		want := []string{"a.png", "a2.png", "b.png", "b2.png"}
		for i, name := range want {
			if got[i].Name != name {
				t.Fatalf("got[%d].Name = %q, want %q", i, got[i].Name, name)
			}
		}
	})

	t.Run("nil_a_returns_b", func(t *testing.T) {
		got := mergePromptImages(nil, b)
		if len(got) != 2 || got[0].Name != "b.png" || got[1].Name != "b2.png" {
			t.Fatalf("nil a = %+v", got)
		}
	})

	t.Run("empty_a_returns_b", func(t *testing.T) {
		got := mergePromptImages([]models.PromptImage{}, b)
		if len(got) != 2 || got[0].Name != "b.png" {
			t.Fatalf("empty a = %+v", got)
		}
	})

	t.Run("nil_b_returns_a", func(t *testing.T) {
		got := mergePromptImages(a, nil)
		if len(got) != 2 || got[0].Name != "a.png" || got[1].Name != "a2.png" {
			t.Fatalf("nil b = %+v", got)
		}
	})

	t.Run("empty_b_returns_a", func(t *testing.T) {
		got := mergePromptImages(a, []models.PromptImage{})
		if len(got) != 2 || got[0].Name != "a.png" {
			t.Fatalf("empty b = %+v", got)
		}
	})

	t.Run("both_empty", func(t *testing.T) {
		got := mergePromptImages(nil, nil)
		if len(got) != 0 {
			t.Fatalf("both nil = %+v", got)
		}
		got = mergePromptImages([]models.PromptImage{}, []models.PromptImage{})
		if len(got) != 0 {
			t.Fatalf("both empty = %+v", got)
		}
	})
}

// plan coverage: g1.2 — chatResultToEvents must stay a thin wrapper over
// AcpEvents (no separate truncate copy). Long Thought equals full text.
func TestChatResultToEventsSharesAcpEventsFullThought(t *testing.T) {
	long := strings.Repeat("思", 2000) // >4000 UTF-8 bytes
	if len(long) <= 4000 {
		t.Fatalf("fixture too short: %d", len(long))
	}
	res := &sandbox.ChatResult{Thought: long, Narration: "ok"}
	viaWrapper := chatResultToEvents(res)
	viaShared := res.AcpEvents()
	if len(viaWrapper) != len(viaShared) {
		t.Fatalf("len wrapper=%d shared=%d", len(viaWrapper), len(viaShared))
	}
	for i := range viaWrapper {
		if !reflect.DeepEqual(viaWrapper[i], viaShared[i]) {
			t.Fatalf("event[%d] diverged: wrapper=%+v shared=%+v", i, viaWrapper[i], viaShared[i])
		}
	}
	var thought string
	for _, e := range viaWrapper {
		if e.Kind == "thought" {
			thought = e.Text
			break
		}
	}
	if thought != long {
		t.Fatalf("wrapper thought len=%d want %d (must not re-truncate)", len(thought), len(long))
	}
	if strings.Contains(thought, "…(truncated)") {
		t.Fatal("wrapper must not append truncated suffix")
	}
}
