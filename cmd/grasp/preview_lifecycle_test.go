package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func previewInstallation(t *testing.T) (*installationServices, *config.Config) {
	t.Helper()
	cfg := compiledServiceConfig(t)
	return openPreviewInstallation(t, cfg), cfg
}

func openPreviewInstallation(t *testing.T, cfg *config.Config) *installationServices {
	t.Helper()
	services, _ := openConfiguredServices(t, cfg)
	core, err := startInstallationServices(t.Context(), cfg, services)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	return core
}

func closePreviewTestResource(t *testing.T, resource io.Closer) {
	t.Helper()
	if err := resource.Close(); err != nil {
		t.Error(err)
	}
}

func openPreviewTestProject(t *testing.T, core *installationServices, fg *sandboxtest.FakeGateway) *projectServices {
	t.Helper()
	return openTestProject(t, core, fg.Client(), fg.Commands.Run)
}

func openTestProject(t *testing.T, core *installationServices, client *gateway.GatewayClient, execute gateway.CommandExecutor) *projectServices {
	t.Helper()
	residents := core.Sandbox.OpenResidents(client, sandboxtest.InstallationID)
	workspaces := core.Projects.Service.Open(residents.AcquireProject)
	t.Cleanup(workspaces.Stop)
	project := core.AgentLoop.Project
	sessions, err := project.Open(workspaces, residents)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sessions.StopQueueEdits)
	manager := gateway.NewManager(client, gateway.ManagerOptions{Executor: execute, InstallationID: sandboxtest.InstallationID})
	app, stopApp, err := core.Preview.Open(manager)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stopApp)
	return &projectServices{service: workspaces, sessions: sessions, sandboxes: residents, preview: app}
}

func TestPreviewSurvivesDesktopStop(t *testing.T) {
	core, _ := previewInstallation(t)
	fg := sandboxtest.New(t)
	project := openPreviewTestProject(t, core, fg)
	call := seedPreviewApp(t, core, fg)
	host := core.Mcp.Host
	register := func() previewtypes.PreviewPort {
		t.Helper()
		if text, failed := mcptest.Call(t, host, grants.ToolSetPreview, call); failed {
			t.Fatal(text)
		}
		reg, err := project.preview.ActivePreview(call.SessionID)
		if err != nil || reg == nil || reg.Port != 3080 || reg.KeepalivePID != 4242 || reg.ProxyURL != "/preview/chat/3080/" {
			t.Fatalf("set_preview registration: %+v", reg)
		}
		return *reg
	}
	h := &handlers.Handlers{MCP: host, Preview: project.preview, Sbx: project.sandboxes}
	router := gin.New()
	router.GET("/preview/:sessionId/:port/*path", h.PreviewProxy)
	proxy := httptest.NewServer(router)
	t.Cleanup(proxy.Close)
	visit := func(reg previewtypes.PreviewPort) {
		t.Helper()
		resp, err := proxy.Client().Get(proxy.URL + reg.ProxyURL + "hello")
		if err != nil {
			t.Fatal(err)
		}
		defer closePreviewTestResource(t, resp.Body)
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK || string(body) != "hello" {
			t.Fatalf("proxy: HTTP %d %q, %v", resp.StatusCode, body, err)
		}
		if got, err := project.preview.ActivePreview(call.SessionID); err != nil || got == nil || got.RegistrationID != reg.RegistrationID {
			t.Fatalf("lost registration %d: %+v", reg.RegistrationID, got)
		}
	}
	reg := register()
	visit(reg)
	if err := core.features.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	stop := func() {
		if err := core.features.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(stop)
	active := core.Http.Handlers.VNCPreview
	if plugintest.Selected("desktop-browser") != (active != nil && active()) {
		t.Fatal("desktop availability does not match profile")
	}
	visit(reg)
	stop()
	stop()
	if active != nil && active() {
		t.Fatal("desktop still published")
	}
	visit(reg)
	visit(register())
}

func seedPreviewApp(t *testing.T, core *installationServices, fg *sandboxtest.FakeGateway) toolapi.Invocation {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.Path[1:])
	}))
	t.Cleanup(upstream.Close)
	name := sandboxtest.LocalID("preview")
	fg.Seed(name)
	fg.SetEndpoints(name, map[string]string{
		"3080": upstream.Listener.Addr().String(), "session": "127.0.0.1:34567", "ssh": "127.0.0.1:2222",
	})
	t.Cleanup(fg.Commands.Set(func(context.Context, string, io.Reader) ([]byte, error) {
		return []byte("OK pid=4242\n"), nil
	}))
	db := core.Storage.DB
	authtest.SeedAccount(t, db, "alice", "fixture", false)
	agent := agentapi.Agent{Name: "app", AcpBackend: clicatalog.BackendCursor, Capabilities: &grants.AgentCapabilities{Tools: []string{grants.ToolSetPreview}}}
	if err := core.Agent.Catalog.Save(agent); err != nil {
		t.Fatal(err)
	}
	sb := sandboxschema.Sandbox{Name: name, ProjectID: "project", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	chat := conversationschema.Conversation{
		ID: "chat", UserID: sb.ProjectOwner, ProjectID: sb.ProjectID, SandboxID: sb.ID, AgentName: agent.Name,
		Status: sessionstate.Running, ChatID: "guest-chat", ToolToken: mcp.NewToken(),
	}
	if err := db.Create(&chat).Error; err != nil {
		t.Fatal(err)
	}
	return toolapi.Invocation{SessionID: chat.ID, Token: chat.ToolToken, Arguments: map[string]any{"port": 3080}}
}

func TestProjectCloseReleasesDesktopAndPreview(t *testing.T) {
	core, _ := previewInstallation(t)
	fg := sandboxtest.New(t)
	project, err := startProjectServices(t.Context(), t.Context(), core, fg.Client(), sandboxtest.InstallationID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(project.close)
	stop, err := startBackground(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stop(context.WithoutCancel(t.Context())) })
	call := seedPreviewApp(t, core, fg)
	call.Arguments = map[string]any{"url": "https://app.example.test"}
	if text, failed := mcptest.Call(t, core.Mcp.Host, grants.ToolSetPreview, call); failed {
		t.Fatal(text)
	}
	if err := stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	project.close()
	project.close()
	call.Arguments["url"] = "https://after-close.example.test"
	if _, failed := core.Preview.SetPreview(t.Context(), call); !failed {
		t.Fatal("tool still bound after project shutdown")
	}
	if got, err := project.preview.ActivePreview(call.SessionID); err != nil || got == nil || got.URL != "https://app.example.test" {
		t.Fatalf("project shutdown lost persisted preview: %+v, %v", got, err)
	}
	if active := core.Http.Handlers.VNCPreview; active != nil && active() {
		t.Fatal("desktop after shutdown")
	}
}
