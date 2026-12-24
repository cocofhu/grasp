package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent-loop/browser"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/previewtest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestLookupPreviewAndResolveDesktop(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/p.db")
	if err != nil {
		t.Fatal(err)
	}
	fg := sandboxtest.New(t)
	fg.Seed(sandboxtest.LocalID("sb1"))
	fg.SetEndpoints(sandboxtest.LocalID("sb1"), map[string]string{
		"session": "10.0.0.5:34567",
		"3000":    "10.0.0.5:3000",
	})
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	skills := agentcatalogtest.New(t.TempDir())
	hostMCP := mcptest.NewHost(artifacttest.New(t, db, 0).API())
	sbx := resident.New(sandboxtest.ResidentStores(db), mgr, skills, hostMCP, resident.Options{Max: 2, IdleTTL: time.Minute}, ledgertest.Writer(db))
	preview := previewtest.New(db, mgr, preview.Options{})
	hostMCP.SetPreviewStore(preview)

	_ = preview.ReplacePreview(t.Context(), mcp.PreviewPort{
		SessionID: "r1", Port: 3000, Label: "web",
		SandboxName: sandboxtest.LocalID("sb1"), Healthy: true,
		RegisteredAt: time.Now(),
	})
	_ = db.Create(&sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("sb1"), Status: "running",
	}).Error

	h := &Handlers{MCP: hostMCP, Preview: preview, Sbx: sbx}
	if reg := h.lookupPreviewRegistration("r1", 3000); reg.RegistrationID == 0 || reg.SandboxName != sandboxtest.LocalID("sb1") {
		t.Fatalf("lookup = %+v", reg)
	}

	if reg := h.lookupPreviewRegistration("r1", 3001); reg.SandboxName != "" || reg.RegistrationID != 0 {
		t.Fatalf("unregistered port resolved to %+v", reg)
	}

	ip, code, msg := h.resolveDesktopSandbox(context.Background(), sandboxtest.LocalID("sb1"))
	if code != 0 || ip == "" {
		t.Fatalf("resolve = %q %d %s", ip, code, msg)
	}

	fg.SetStatus(sandboxtest.LocalID("sb1"), "stopped")
	if _, code, _ = h.resolveDesktopSandbox(context.Background(), sandboxtest.LocalID("sb1")); code != http.StatusGone {
		t.Fatalf("stopped resolve = %d", code)
	}
	if _, code, _ = (&Handlers{}).resolveDesktopSandbox(context.Background(), sandboxtest.LocalID("sb1")); code != http.StatusServiceUnavailable {
		t.Fatalf("nil sbx resolve = %d", code)
	}
}

func TestSandboxVNCDisabledPaths(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/vnc.db")
	if err != nil {
		t.Fatal(err)
	}
	fg := sandboxtest.New(t)
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	skills := agentcatalogtest.New(t.TempDir())
	hostMCP := mcptest.NewHost(artifacttest.New(t, db, 0).API())
	sbx := resident.New(sandboxtest.ResidentStores(db), mgr, skills, hostMCP, resident.Options{Max: 2, IdleTTL: time.Minute}, ledgertest.Writer(db))

	h := &Handlers{Sbx: sbx} // Browser nil
	r := gin.New()
	r.GET("/ws/sandboxes/:sandboxId/vnc", h.SandboxVNC)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/1/vnc", nil))
	if w.Code != http.StatusServiceUnavailable || w.Body.String() != "vnc preview disabled" {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}

	h.Browser = browser.New(&nopSandboxExec{}, browser.Config{})
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/abc/vnc", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/99/vnc", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing sandbox: %d %s", w.Code, w.Body.String())
	}

	// Sbx nil
	h2 := &Handlers{Browser: browser.New(&nopSandboxExec{}, browser.Config{})}
	r2 := gin.New()
	r2.GET("/ws/sandboxes/:sandboxId/vnc", h2.SandboxVNC)
	w = httptest.NewRecorder()
	r2.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/1/vnc", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil sbx: %d", w.Code)
	}
}

type nopSandboxExec struct{}

func (nopSandboxExec) Exec(context.Context, string, time.Duration, ...string) (string, error) {
	return "", nil
}

func (nopSandboxExec) EndpointAddr(context.Context, string, string) (string, error) {
	return "", browser.ErrInternalEndpointMissing
}
