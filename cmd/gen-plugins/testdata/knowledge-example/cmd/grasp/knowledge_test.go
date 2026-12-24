package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	authhttp "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/knowledge/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func startKnowledgeServer(t *testing.T, caps *grants.AgentCapabilities) (*installationServices, http.Handler) {
	t.Helper()
	cfg, services := openCompiledServices(t)
	host := registry.NewConfiguredHost(cfg.DecodePlugin)
	components, err := loadRuntime(host, config.NewBootstrap(t.Context(), cfg), services)
	if err != nil {
		t.Fatal(err)
	}
	// MCP.Connect captures the session authority before node workers start.
	// Supply one test session and leave all other sessions to Agent Loop.
	source := components.AgentLoop.SessionSource
	components.AgentLoop.SessionSource = func(id string) (*grants.AgentCapabilities, bool) {
		if id == "demo" {
			return caps, true
		}
		return source(id)
	}
	components.Mcp.Host.AddScopeSource(func(id string) (string, bool, bool) {
		return "test", id == "demo", id == "demo"
	})
	core := &installationServices{
		services: services, runtimePlugins: components, plugins: host,
		features: registry.NewConfiguredHost(cfg.DecodePlugin),
	}
	t.Cleanup(func() {
		if err := core.close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	if err := core.connectAndStart(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	client := sandboxtest.New(t).Client()
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	project, err := startProjectServices(t.Context(), t.Context(), core, client, core.Identity.Service.TenantID())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(project.close)
	runtime := project.httpRuntime(cfg, lifecycle.NewCoordinator(shutdownHTTPTimeout), core.Identity.Service.SSHKeys, nil)
	router, err := core.Http.Router(runtime)
	if err != nil {
		t.Fatal(err)
	}
	stop, err := startBackground(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	return core, router
}

func TestKnowledgeBindings(t *testing.T) {
	caps := &grants.AgentCapabilities{}
	core, router := startKnowledgeServer(t, caps)
	if err := core.Storage.DB.Create(&schema.KnowledgeDocument{Title: "hello"}).Error; err != nil {
		t.Fatal(err)
	}
	get := func(token string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/knowledge?q=hello", nil)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: token})
		}
		router.ServeHTTP(rec, req)
		return rec
	}
	if rec := get(""); rec.Code != 401 {
		t.Fatalf("anonymous HTTP %d %s", rec.Code, rec.Body.String())
	}
	installation := core.Identity.Auth.Installation
	code, err := installation.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	session, err := installation.Setup(t.Context(), code, "reader", "knowledge-test-reader")
	if err != nil {
		t.Fatal(err)
	}
	if rec := get(session.Token); rec.Code != 200 || !strings.Contains(rec.Body.String(), "query 1, matches 1") {
		t.Fatalf("HTTP %d %s", rec.Code, rec.Body.String())
	}
	if !grants.IsGrantable("search_knowledge") || slices.Contains(grants.PresetTools(), "search_knowledge") {
		t.Fatal("incorrect grant defaults")
	}
	h := core.Mcp.Host
	call := func() string {
		_, reply := h.ServeRPC("demo", "test", []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_knowledge","arguments":{"q":"hello"}}}`))
		return string(reply)
	}
	if reply := call(); !strings.Contains(reply, `"isError":true`) {
		t.Fatalf("ungranted %s", reply)
	}
	caps.Tools = []string{"search_knowledge"}
	if reply := call(); !strings.Contains(reply, "query 2, matches 1") {
		t.Fatalf("MCP %s", reply)
	}
	if rec := get(session.Token); rec.Code != 200 || !strings.Contains(rec.Body.String(), "query 3, matches 1") {
		t.Fatalf("shared service HTTP %d %s", rec.Code, rec.Body.String())
	}
}
