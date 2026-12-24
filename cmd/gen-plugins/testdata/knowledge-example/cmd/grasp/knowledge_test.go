package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	authhttp "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/knowledge/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func TestKnowledgeBindings(t *testing.T) {
	cfg := &config.Config{}
	root := t.TempDir()
	cfg.Database.Path = filepath.Join(root, "catalog.db")
	cfg.Storage.BlobsRoot = filepath.Join(root, "files")
	cfg.Engine.ProfilesRoot = filepath.Join(root, "profiles")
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
	if err := services.Storage.DB.Create(&schema.KnowledgeDocument{Title: "hello"}).Error; err != nil {
		t.Fatal(err)
	}
	core, err := startInstallationServices(t.Context(), cfg, services)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	// Install a test-only MCP session authority before the server seals its
	// bindings. HTTP requests use real authentication, including the cookie.
	caps := &grants.AgentCapabilities{}
	core.AgentLoop.SessionSource = func(id string) (*grants.AgentCapabilities, bool) { return caps, id == "demo" }
	client := sandboxtest.New(t).Client()
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	project, err := startProjectServices(t.Context(), t.Context(), cfg, core, client, core.Identity.Service.TenantID())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(project.close)
	runtime := project.httpRuntime(cfg, lifecycle.NewCoordinator(shutdownHTTPTimeout), core.Identity.Service.SSHKeys, nil)
	router, err := core.Http.Router(runtime)
	if err != nil {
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
	h.AddScopeSource(func(session string) (string, bool, bool) { return "test", true, session == "demo" })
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
