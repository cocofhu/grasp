package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/http/router"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func compiledServiceConfig(t *testing.T) *config.Config {
	t.Helper()
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Database = databasetest.SQLite(filepath.Join(root, "installation.db"))
	cfg.Storage.S3 = databasetest.S3Server(t)
	cfg.Sandbox.SSHKeyPath = objecttest.SSHKey(t)

	cfg.Server.FrameAncestors = "https://frame.example.test invalid"
	return cfg
}

func compiledIntegrationConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := compiledServiceConfig(t)
	if os.Getenv("TEST_POSTGRES_DSN") != "" {
		cfg.Database = config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	}
	return cfg
}

func openCompiledServices(t *testing.T) (*config.Config, services) {
	t.Helper()
	cfg := compiledServiceConfig(t)
	components, _ := openConfiguredServices(t, cfg)
	return cfg, components
}

func openConfiguredServices(t *testing.T, cfg *config.Config) (services, lifecycle.Stop) {
	t.Helper()
	var options serviceInputs
	options.Storage.Schema = serverschema.New()
	services, release, err := openServices(t.Context(), cfg, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := release(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	return services, release
}

func TestCompiledFeatureConnectionFailure(t *testing.T) {
	cfg, services := openCompiledServices(t)
	host := registry.NewConfiguredHost(cfg.DecodePlugin)
	components, err := loadRuntime(host, config.NewBootstrap(t.Context(), cfg), services)
	if err != nil {
		t.Fatal(err)
	}
	features := registry.NewConfiguredHost(cfg.DecodePlugin)
	core := &installationServices{services: services, runtimePlugins: components, plugins: host, features: features}
	t.Cleanup(func() {
		if err := core.close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	started := false
	_, err = registry.Register(host, "probe", struct{}{}, func(env registry.Env, in struct{}) (struct{}, error) {
		env.OnStart(func(context.Context) (lifecycle.Stop, error) {
			started = true
			return func(context.Context) error { return nil }, nil
		})
		return in, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	core.AgentLoop.SessionSource = nil
	err = core.connectAndStart(t.Context(), cfg)
	if started {
		t.Fatal("started a node worker before connection succeeded")
	}
	if startErr := host.Start(t.Context()); !errors.Is(startErr, registry.ErrFrozen) {
		t.Fatalf("started failed node host: %v", startErr)
	}
	if err == nil || !strings.Contains(err.Error(), "connect mcp") {
		t.Fatalf("missing session source: %v", err)
	}
	if err := features.Start(t.Context()); !errors.Is(err, registry.ErrFrozen) {
		t.Fatalf("started failed feature host: %v", err)
	}
	if code, _ := core.Mcp.Host.ServeRPC("unbound", "test", nil); code != http.StatusServiceUnavailable {
		t.Fatalf("MCP catalog published after failed connection: %d", code)
	}
	if r, err := core.Http.Router(handlers.Runtime{}); err == nil || r != nil {
		t.Fatal("HTTP published after failed connection")
	}
}

// Exercise the generated server root in the physically pruned product as well
// as the full build. A headless build must not depend on a Web output field.
func TestCompiledRuntimeBindings(t *testing.T) {
	credentialtest.SetKey(t)
	guest, starts, _ := platformGuest(t)
	cfg := compiledIntegrationConfig(t)
	cfg.Server.MCPAdvertise = guest
	services, _ := openConfiguredServices(t, cfg)
	host := registry.NewConfiguredHost(cfg.DecodePlugin)
	components, err := loadRuntime(host, config.NewBootstrap(t.Context(), cfg), services)
	if err != nil {
		t.Fatal(err)
	}
	source := components.AgentLoop.SessionSource
	components.AgentLoop.SessionSource = func(id string) (*grants.AgentCapabilities, bool) {
		if id == "unbound" {
			return &grants.AgentCapabilities{Tools: []string{"read_reference", "get_history"}}, true
		}
		return source(id)
	}
	components.Mcp.Host.AddScopeSource(func(id string) (string, bool, bool) {
		return "test-token", id == "unbound", id == "unbound"
	})
	historyCall := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_history"}}`)
	if status, _ := components.Mcp.Host.ServeRPC("unbound", "test-token", historyCall); status != http.StatusServiceUnavailable {
		t.Fatalf("history before feature connection: HTTP %d", status)
	}
	t.Cleanup(func() {
		if err := host.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	residents := &platformResident{components.Sandbox.OpenResidents(sandboxtest.Client(guest, ""), sandboxtest.InstallationID)}
	workspaces := services.Projects.Service.Open(func(context.Context, string, string, []reporef.SessionRepo) (worktree.Client, func(), error) {
		return emptyCheckout{}, func() {}, nil
	})
	t.Cleanup(workspaces.Stop)
	if _, err := components.AgentLoop.Project.Open(workspaces, residents); err == nil {
		t.Fatal("opened sessions before feature binding")
	}
	features := registry.NewConfiguredHost(cfg.DecodePlugin)
	core := &installationServices{services: services, runtimePlugins: components, plugins: host, features: features}
	if _, _, err := core.Preview.Open(&gateway.Manager{}); err == nil {
		t.Fatal("started preview before sessions opened")
	}
	if err := core.connectAndStart(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	status, response := components.Mcp.Host.ServeRPC("unbound", "test-token", historyCall)
	if status != http.StatusOK || !bytes.Contains(response, []byte(`"isError":true`)) || !bytes.Contains(response, []byte("conversation history is unavailable")) {
		t.Fatalf("history for an unbound session: HTTP %d %s", status, response)
	}
	if (components.Http.Handlers.SessionArtifacts != nil) != plugintest.Selected("artifact") {
		t.Fatal("optional routes do not match selected features")
	}
	sessions, err := components.AgentLoop.Project.Open(workspaces, residents)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sessions.StopQueueEdits)
	checkSandboxHelpers(t, residents.Manager())
	if _, err := components.AgentLoop.Project.Open(workspaces, residents); err == nil {
		t.Fatal("opened project sessions twice")
	}
	services.Agent.Logins.Start(t.Context())
	project := &projectServices{service: workspaces, sessions: sessions, sandboxes: residents.Service}
	checkPreviewBindings(t, core, project)
	h := components.Http.Handlers
	checkRouteBindings(t, components.Http.Routes, services)
	checkHTTPBindings(t, h, services)
	runtime := project.httpRuntime(cfg, lifecycle.NewCoordinator(shutdownHTTPTimeout), services.Identity.Service.SSHKeys)
	router := checkRuntimeRouter(t, components, runtime)
	if h.Preview != project.preview {
		t.Fatal("HTTP must use the same preview service as MCP")
	}
	if err := features.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := features.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	checkDesktopRoutes(t, router, h)
	checkPageHarness(t, router, h)
	checkWorkspaceChangeMount(t, router, services)
	checkArtifactMount(t, components, router)
	checkReferenceCatalog(t, core, project, router, starts)
	if h.WebEnabled != plugintest.Selected("web") {
		t.Fatalf("Web delivery enabled=%t", h.WebEnabled)
	}
	var want []string
	if plugintest.Selected("web") {
		want = []string{"https://frame.example.test"}
	}
	if !slices.Equal(h.WorkspaceFrameAncestors(), want) {
		t.Fatalf("web embedding policy: %v, want %v", h.FrameAncestors, want)
	}
	if err := host.Start(t.Context()); err == nil {
		t.Fatal("runtime started twice")
	}
}

// Probe the selected product with a real session cookie, even after pruning
// the optional plugin and its schema from the build tree.
func checkWorkspaceChangeMount(t *testing.T, router http.Handler, s services) {
	t.Helper()
	authtest.SeedAccount(t, s.Storage.DB, "reader", "fixture-password", false)
	login, err := s.Identity.Auth.Sessions.Login(t.Context(), "reader", "fixture-password")
	if err != nil {
		t.Fatal(err)
	}
	row := conversationapi.Session{ID: "changes-chat", UserID: login.Username, ProjectID: "project", SpaceID: "shared"}
	if err := s.Conversation.ExecutionRecords.Active.CreateSession(&row); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path string
		status       int
		contains     string
	}{
		{http.MethodGet, "/messages", http.StatusOK, `"messages"`},
		{http.MethodGet, "/changes", http.StatusOK, `"no_repositories"`},
		{http.MethodPost, "/changes/refresh", http.StatusConflict, `"workspace_unavailable"`},
		{http.MethodGet, "/changes/missing/files/file", http.StatusNotFound, `"workspace_change_not_found"`},
	} {
		path := "/api/conversations/" + row.ID + tc.path
		req := httptest.NewRequestWithContext(t.Context(), tc.method, path, nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: login.Token})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if tc.path != "/messages" && !plugintest.Selected("workspace-changes") {
			tc.status, tc.contains = http.StatusNotFound, "not found: "+path
		}
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
			t.Errorf("%s %s: got %d %s, want %d containing %q", tc.method, path, w.Code, w.Body, tc.status, tc.contains)
		}
	}
}

func checkRuntimeRouter(t *testing.T, components runtimePlugins, runtime handlers.Runtime) http.Handler {
	t.Helper()
	h := components.Http.Handlers
	for name, unset := range map[string]func(*handlers.Runtime){
		"SSHKeys":     func(r *handlers.Runtime) { r.SSHKeys = nil },
		"Shutdown":    func(r *handlers.Runtime) { r.Shutdown = (*lifecycle.Coordinator)(nil) },
		"Maintenance": func(r *handlers.Runtime) { r.Maintenance = nil },
	} {
		missing := runtime
		unset(&missing)
		router, err := components.Http.Router(missing)
		if err == nil || !strings.Contains(err.Error(), name) || router != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
		if h.Projects != nil || h.Sbx != nil {
			t.Fatalf("partially bound HTTP with missing %s", name)
		}
	}
	r, err := components.Http.Router(runtime)
	if err != nil || r == nil {
		t.Fatalf("HTTP router: %v", err)
	}
	if h.Sbx != runtime.Sandbox || h.Projects != runtime.Projects || h.Preview != runtime.Preview {
		t.Fatal("incomplete project bindings")
	}
	if h.Conversation != runtime.Conversation {
		t.Fatal("incomplete conversation bindings")
	}
	checkGatewayMount(t, r)
	if h.Shutdown != runtime.Shutdown || h.Maintenance == nil || h.SSHKeys != runtime.SSHKeys {
		t.Fatal("incomplete server bindings")
	}
	replacement := runtime
	replacement.SSHKeys = nil
	if duplicate, err := components.Http.Router(replacement); err == nil || duplicate != nil || h.SSHKeys != runtime.SSHKeys {
		t.Fatal("replaced published HTTP runtime")
	}
	checkGatewayMount(t, r)
	return r
}

func checkGatewayMount(t *testing.T, router http.Handler) {
	t.Helper()
	want := http.StatusNotFound
	if plugintest.Selected("ssh-gateway") {
		want = http.StatusUnauthorized
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/ssh-gateway", nil))
	if w.Code != want {
		t.Fatalf("SSH gateway before startup: got HTTP %d, want %d", w.Code, want)
	}
}

func checkPreviewBindings(t *testing.T, core *installationServices, project *projectServices) {
	t.Helper()
	previews, stopPreview, err := core.Preview.Open(&gateway.Manager{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stopPreview)
	project.preview, project.stopPreview = previews, stopPreview
	if _, _, err := core.Preview.Open(&gateway.Manager{}); err == nil {
		t.Fatal("started preview twice")
	}
	const url = "https://app.example.test"
	call := toolapi.Invocation{SessionID: "compiled-preview", Arguments: map[string]any{"url": url}}
	if text, failed := core.Preview.SetPreview(t.Context(), call); failed {
		t.Fatal(text)
	}
	if got, err := previews.ActivePreview(call.SessionID); err != nil || got == nil || got.URL != url {
		t.Fatalf("HTTP and the tool use different registrations: %+v, %v", got, err)
	}
}

// Exercise the real generated route after physical source pruning, including
// the Web SPA fallback in products which omit only Page Harness.
func checkPageHarness(t *testing.T, router http.Handler, h *handlers.Handlers) {
	t.Helper()
	selected := plugintest.Selected("page-harness")
	if want := selected && plugintest.Selected("web"); (h.Embed != nil) != want {
		t.Fatalf("expected drawer authentication installed=%t", want)
	}
	if selected != (h.PageHarness != nil) {
		t.Fatalf("page harness selected=%t, installed=%t", selected, h.PageHarness != nil)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/preview-pick.js", nil))
	if !selected {
		if w.Code != http.StatusNotFound {
			t.Fatalf("unselected picker status=%d", w.Code)
		}
		return
	}
	script, err := os.ReadFile("../../plugins/page-harness/assets/preview-pick.js")
	if err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), script) || !bytes.Equal(h.PageHarness.Script, script) {
		t.Fatalf("script response status %d and size %d, want %d and %d bytes", w.Code, w.Body.Len(), http.StatusOK, len(script))
	}
	for key, want := range map[string]string{
		"Content-Type":                 "application/javascript; charset=utf-8",
		"Cache-Control":                "public, max-age=300",
		"Access-Control-Allow-Origin":  "*",
		"Cross-Origin-Resource-Policy": "cross-origin",
	} {
		if got := w.Header().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func checkRouteBindings(t *testing.T, inputs *router.RouteInputs, services services) {
	t.Helper()
	if inputs.Conversation.PlatformStatus != services.Conversation.PlatformStatus {
		t.Fatal("conversation routes did not receive the registered platform status reader")
	}
	if routes := inputs.Usage; routes.Ledger != services.Usage.Ledger || routes.Pricing != services.Identity.Pricing {
		t.Fatal("usage routes did not receive the registered ledger and price settings")
	}
	if routes := inputs.Agent; routes.GitHubDevice != services.Agent.GitHubDevice || routes.CodexDevice != services.Agent.CodexDevice {
		t.Fatal("agent routes did not receive the registered device login services")
	}
	if inputs.Agent.Catalog != services.Agent.Catalog || inputs.Projects.Repositories != services.Projects.Repositories {
		t.Fatal("catalog routes did not receive the registered agent and repository services")
	}
	if inputs.Conversation.Notifications != services.Conversation.Notifications {
		t.Fatal("conversation routes did not receive the registered notification service")
	}
}

func checkHTTPBindings(t *testing.T, h *handlers.Handlers, s services) {
	t.Helper()
	if h == nil || h.Auth == nil || h.Settings != s.Identity.Settings || h.Audit != s.Identity.Audit {
		t.Fatal("HTTP did not receive the registered identity services")
	}
	if h.Agents != s.Agent.Catalog {
		t.Fatal("HTTP did not receive the registered agent catalog")
	}
	if err := h.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// The default product must never start a proxy. Only Artifact contributes
// a file to the installation archive.
func checkSandboxHelpers(t *testing.T, manager *gateway.Manager) {
	t.Helper()
	var installs int
	execute := func(_ context.Context, _ string, input io.Reader) ([]byte, error) {
		installs++
		if input == nil {
			t.Error("unexpected proxy command")
			return nil, nil
		}
		data, err := io.ReadAll(input)
		if err != nil || !bytes.Contains(data, []byte("usr/local/bin/artifact-upload")) || bytes.Contains(data, []byte("usr/local/bin/grasp-mcp-spa-proxy")) {
			t.Errorf("unexpected helper archive: %v", err)
		}
		return nil, nil
	}
	manager.EnsureHelpers(t.Context(), &gateway.Sandbox{ID: "compiled", Executor: execute})
	if installs > 1 || (installs == 1) != plugintest.Selected("artifact") {
		t.Fatalf("helper installs = %d, artifact selected = %v", installs, plugintest.Selected("artifact"))
	}
}

// Exercise the generated HTTP mount, live MCP store and teardown together.
func checkArtifactMount(t *testing.T, components runtimePlugins, first http.Handler) {
	t.Helper()
	const endpoint = "/_internal/doctor/artifact-sessions"
	const key = "local-diagnostic-test"
	t.Setenv("GRASP_DOCTOR_TOKEN", key)
	request := func(r http.Handler, method, path, token, cleanup, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Grasp-Doctor-Cleanup", cleanup)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	// Re-mount the already bound handlers to verify reuse of the diagnostic
	// scope. The runtime binding itself must remain single-use.
	second := components.Http.Routes.Router(components.Http.Handlers, nil)
	// The authenticated file endpoints disappear along with the provider.
	want := http.StatusUnauthorized
	if !plugintest.Selected("artifact") {
		want = http.StatusNotFound
	}
	for _, path := range []string{"/api/artifacts", "/api/artifacts/doc/raw", "/api/artifacts/doc/download?revision=1", "/api/conversations/chat/artifacts/pack"} {
		if response := request(first, http.MethodGet, path, "", "", ""); response.Code != want {
			t.Fatalf("GET %s: got %d, want %d", path, response.Code, want)
		}
	}
	w := request(second, http.MethodPost, endpoint, key, "", "")
	if !plugintest.Selected("artifact") {
		if w.Code != http.StatusNotFound {
			t.Fatalf("unexpected diagnostic route: %d", w.Code)
		}
		return
	}
	var scope map[string]string
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &scope) != nil {
		t.Fatalf("create scope: %d", w.Code)
	}
	const write = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"probe.txt","content":"round trip"}}}`
	sessionID := scope["session_a"]
	w = request(first, http.MethodPost, "/mcp/sessions/"+sessionID, scope["token_a"], "", write)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("ok: wrote")) {
		t.Fatalf("write: %d %s", w.Code, w.Body)
	}
	store := components.Http.Handlers.SessionArtifacts.(attachments.Service)
	if data, ok, err := store.LookupContent(t.Context(), sessionID, "probe.txt"); err != nil || !ok || data != "round trip" {
		t.Fatalf("read: %q %t %v", data, ok, err)
	}
	w = request(first, http.MethodDelete, endpoint+"/"+scope["id"], key, scope["cleanup_token"], "")
	if w.Code != http.StatusNoContent {
		t.Fatalf("cleanup: %d", w.Code)
	}
	if _, found, err := store.LookupContent(t.Context(), sessionID, "probe.txt"); err != nil || found {
		t.Fatalf("after cleanup: %t %v", found, err)
	}
}

func checkReferenceCatalog(t *testing.T, core *installationServices, project *projectServices, router http.Handler, starts <-chan runnerStart) {
	t.Helper()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/conversations/references/search?lane=github", nil))
	if (w.Code == http.StatusUnauthorized) != plugintest.Selected("reference") {
		t.Fatalf("unexpected reference search status %d", w.Code)
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/mcp/sessions/catalog/references/ref", nil))
	if (w.Code == http.StatusUnauthorized) != plugintest.Selected("reference/artifact") || (w.Code != http.StatusNotFound && w.Code != http.StatusUnauthorized) {
		t.Fatalf("unexpected reference download status %d", w.Code)
	}
	tools := []string{"get_history"}
	if plugintest.Selected("reference") {
		tools = append(tools, "read_reference")
	}
	id := seedPlatformChats(t, core, project, tools, "catalog")[0]
	receipt, err := project.sessions.QueueTurn(id, "alice", opsapi.TurnInput{ClientMessageID: "list", Text: "list tools"})
	if err != nil {
		t.Fatal(err)
	}
	item := awaitRunnerStart(t, starts, receipt.UserMsgID)
	list := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	host := core.Mcp.Host
	if status, _ := host.ServeRPC(id, "", list); status != http.StatusUnauthorized {
		t.Fatalf("anonymous tools/list: %d", status)
	}
	status, raw := host.ServeRPC(id, item.token, list)
	close(item.complete)
	sandboxtest.WaitFor(t, "catalog turn completion", func() bool { return project.sessions.ActiveCount() == 0 })
	if denied, _ := host.ServeRPC(id, item.token, list); denied != http.StatusUnauthorized {
		t.Fatalf("tools/list after completion: %d", denied)
	}
	if bytes.Contains(raw, []byte(item.token)) {
		t.Fatal("credential in tools/list response")
	}
	var response struct {
		Result struct {
			Tools []struct{ Name, Description string }
		}
	}
	if status != http.StatusOK || json.Unmarshal(raw, &response) != nil {
		t.Fatalf("list tools: %d %s", status, raw)
	}
	descriptions := map[string]string{}
	for _, tool := range response.Result.Tools {
		descriptions[tool.Name] = tool.Description
	}
	desc, ok := descriptions["read_reference"]
	if descriptions["get_history"] == "" || ok != plugintest.Selected("reference") {
		t.Fatalf("unexpected conversation tools: %v", descriptions)
	}
	for part, text := range map[string]string{"conversation": "For a session", "artifact": "pinned revision", "github": "GitHub"} {
		if strings.Contains(desc, text) != plugintest.Selected("reference/"+part) {
			t.Errorf("unexpected %s help: %s", part, desc)
		}
	}
}

func checkDesktopRoutes(t *testing.T, router http.Handler, h *handlers.Handlers) {
	t.Helper()
	selected := plugintest.Selected("desktop-browser")
	if (h.VNCPreview != nil) != selected || (selected && !h.VNCPreview()) {
		t.Fatalf("desktop registration selected=%t", selected)
	}
	want := http.StatusNotFound
	if selected {
		want = http.StatusUnauthorized
	}
	audio := httptest.NewRecorder()
	router.ServeHTTP(audio, httptest.NewRequest(http.MethodGet, "/sandbox-audio/42/ws", nil))
	if audio.Code != http.StatusNotFound {
		t.Fatalf("unexpected standalone audio route: %d", audio.Code)
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/sandbox-vnc/42/ws"},
		{http.MethodGet, "/api/sandboxes/42/desktop"},
		{http.MethodPut, "/api/sandboxes/42/desktop/control"},
		{http.MethodGet, "/api/sandboxes/42/desktop/clipboard"},
		{http.MethodPut, "/api/sandboxes/42/desktop/clipboard"},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(route.method, route.path, nil))
		if w.Code != want {
			t.Fatalf("%s %s: HTTP %d, want %d", route.method, route.path, w.Code, want)
		}
	}
}
