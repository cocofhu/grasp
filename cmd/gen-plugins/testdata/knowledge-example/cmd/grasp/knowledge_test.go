package main

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/knowledge/schema"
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
	if err := loadFeatures(registry.NewConfiguredHost(cfg.DecodePlugin), config.NewBootstrap(t.Context(), cfg), services, core.runtimePlugins); err != nil {
		t.Fatal(err)
	}
	// Verify that the authenticated group is used. Then isolate the two
	// adapters with an in-memory request and a test-only session authority.
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		core.Http.Router().ServeHTTP(rec, httptest.NewRequest("GET", "/api/knowledge?q=hello", nil))
		return rec
	}
	if rec := get(); rec.Code != 401 {
		t.Fatalf("anonymous HTTP %d %s", rec.Code, rec.Body.String())
	}
	core.Http.Handlers.Auth = nil
	if rec := get(); rec.Code != 200 || !strings.Contains(rec.Body.String(), "query 1, matches 1") {
		t.Fatalf("HTTP %d %s", rec.Code, rec.Body.String())
	}
	if !grants.IsGrantable("search_knowledge") || slices.Contains(grants.PresetTools(), "search_knowledge") {
		t.Fatal("incorrect grant defaults")
	}
	h := core.Mcp.Host
	h.AddScopeSource(func(session string) (string, bool, bool) { return "test", true, session == "demo" })
	caps := &grants.AgentCapabilities{}
	h.SetSessionSource(func(id string) (*grants.AgentCapabilities, bool) { return caps, id == "demo" })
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
	if rec := get(); rec.Code != 200 || !strings.Contains(rec.Body.String(), "query 3, matches 1") {
		t.Fatalf("shared service HTTP %d %s", rec.Code, rec.Body.String())
	}
}
