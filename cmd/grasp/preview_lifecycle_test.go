package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func previewInstallation(t *testing.T) *installationServices {
	t.Helper()
	cfg, services := openCompiledServices(t)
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

func TestPreviewSurvivesDesktopStop(t *testing.T) {
	core := previewInstallation(t)
	fg := sandboxtest.New(t)
	residents := core.Sandbox.OpenResidents(fg.Client(), sandboxtest.InstallationID)
	workspaces := core.Projects.Service.Open(residents.AcquireProject)
	t.Cleanup(workspaces.Stop)
	project := core.AgentLoop.Project
	sessions, err := project.Open(workspaces, residents)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sessions.StopQueueEdits)
	manager := gateway.NewManager(fg.Client(), gateway.ManagerOptions{Executor: fg.Commands.Run, InstallationID: sandboxtest.InstallationID})
	app, stopApp, err := project.StartPreview(manager)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stopApp)

	call := seedPreviewApp(t, core, fg)
	host := core.Mcp.Host
	register := func() mcp.PreviewPort {
		t.Helper()
		if text, failed := host.ToolSetPreview(t.Context(), call); failed {
			t.Fatal(text)
		}
		reg, ok := host.ActivePreview(call.SessionID)
		if !ok || reg.Port != 3080 || reg.KeepalivePID != 4242 || reg.ProxyURL != "/preview/chat/3080/" {
			t.Fatalf("set_preview registration: %+v", reg)
		}
		return reg
	}
	h := &handlers.Handlers{MCP: host, Preview: app, Sbx: residents}
	router := gin.New()
	router.GET("/preview/:sessionId/:port/*path", h.PreviewProxy)
	proxy := httptest.NewServer(router)
	t.Cleanup(proxy.Close)
	visit := func(reg mcp.PreviewPort) {
		t.Helper()
		resp, err := proxy.Client().Get(proxy.URL + reg.ProxyURL + "hello")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK || string(body) != "hello" {
			t.Fatalf("proxy: HTTP %d %q, %v", resp.StatusCode, body, err)
		}
		if got, ok := host.ActivePreview(call.SessionID); !ok || got.RegistrationID != reg.RegistrationID {
			t.Fatalf("lost registration %d: %+v", reg.RegistrationID, got)
		}
	}
	reg := register()
	visit(reg)
	desktop, stopDesktop, err := project.StartDesktop(residents.Manager())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stopDesktop)
	// The second sweeper starts before binding fails. The bubble cannot
	// complete if rollback leaves that worker behind.
	synctest.Test(t, func(t *testing.T) {
		if d, stop, err := project.StartDesktop(residents.Manager()); err == nil || d != nil || stop != nil {
			t.Fatal("duplicate desktop acquired the live display hook")
		}
	})
	visit(reg)
	stopDesktop()
	stopDesktop()
	if _, err := desktop.OpenInSandbox(t.Context(), reg.SandboxName, "127.0.0.1", "about:blank"); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped desktop accepted work: %v", err)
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
	t.Cleanup(fg.Commands.Set(func(context.Context, string, int, string, io.Reader) ([]byte, error) {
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
	core := previewInstallation(t)
	fg := sandboxtest.New(t)
	project, err := startProjectServices(t.Context(), t.Context(), core, fg.Client(), sandboxtest.InstallationID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(project.close)
	reg := mcp.PreviewPort{SessionID: "close", Port: 3080}
	if err := project.preview.ReplacePreview(t.Context(), reg); err != nil {
		t.Fatal(err)
	}
	project.close()
	project.close()
	if _, ok := core.Mcp.Host.ActivePreview(reg.SessionID); ok {
		t.Fatal("preview store still bound after project shutdown")
	}
	if got, err := project.preview.ActivePreview(reg.SessionID); err != nil || got == nil || got.Port != reg.Port {
		t.Fatalf("project shutdown lost persisted preview: %+v, %v", got, err)
	}
	if _, err := project.browser.OpenInSandbox(t.Context(), "sb", "127.0.0.1", "about:blank"); !errors.Is(err, context.Canceled) {
		t.Fatalf("desktop after shutdown: %v", err)
	}
}
