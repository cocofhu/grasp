package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/featurewire"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/internal/serverschema"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

// Exercise the generated server root in the physically pruned product as well
// as the full build. A headless build must not depend on a Web output field.
func TestCompiledRuntimeBindings(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(root, "installation.db")
	cfg.Storage.BlobsRoot = filepath.Join(root, "files")
	cfg.Engine.ProfilesRoot = filepath.Join(root, "profiles")
	cfg.Server.FrameAncestors = "https://frame.example.test invalid"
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
	host := registry.NewConfiguredHost(cfg.DecodePlugin)
	components, err := loadRuntime(host, featurewire.Bootstrap{Context: t.Context(), Config: cfg, CurrentConfig: func() *config.Config { return cfg }}, services)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := host.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	components.AgentLoop.StartLogins(t.Context())
	h := &handlers.Handlers{}
	router := components.Http.Router(h)
	if router == nil {
		t.Fatal("no HTTP router")
	}
	checkPageHarness(t, router, h)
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

// Exercise the real generated route after physical source pruning, including
// the Web SPA fallback in products which omit only Page Harness.
func checkPageHarness(t *testing.T, router http.Handler, h *handlers.Handlers) {
	t.Helper()
	selected := plugintest.Selected("page-harness")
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
