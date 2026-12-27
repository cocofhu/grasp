package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	"github.com/cocofhu/grasp/plugins/desktop-browser/browser"
	httpapi "github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func TestSandboxVNCEarlyNilAndNotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/vnc4.db")
	if err != nil {
		t.Fatal(err)
	}
	fg := sandboxtest.New(t)
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	skills := agentcatalogtest.New(t.TempDir())
	hostMCP := mcptest.NewHost()
	sbx := resident.New(sandboxtest.ResidentStores(db), mgr, skills, hostMCP, resident.Options{Max: 2, IdleTTL: time.Minute}, ledgertest.Writer(db))
	bsvc := browser.New(nil, browser.Config{})

	r := gin.New()
	r.Use(desktopViewerSession("alice"))
	hNilBrowser := newHandlers(&httpapi.Handlers{Sbx: sbx}, nil)
	r.GET("/ws/sandboxes/:sandboxId/vnc-nil-browser", hNilBrowser.SandboxVNC)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/1/vnc-nil-browser", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil browser: %d %s", w.Code, w.Body.String())
	}

	hNilSbx := newHandlers(&httpapi.Handlers{}, bsvc)
	r.GET("/ws/sandboxes/:sandboxId/vnc-nil-sbx", hNilSbx.SandboxVNC)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/1/vnc-nil-sbx", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil sbx: %d %s", w.Code, w.Body.String())
	}

	h := newHandlers(&httpapi.Handlers{Sbx: sbx}, bsvc)
	r.GET("/ws/sandboxes/:sandboxId/vnc", h.SandboxVNC)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/bad/vnc", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/99/vnc", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d %s", w.Code, w.Body.String())
	}

	// Empty name row → not found
	row := sandboxschema.Sandbox{Name: "", ProjectID: "vnc", ProjectOwner: "alice", Status: "running"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/"+utoa(row.ID)+"/vnc", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("empty name: %d %s", w.Code, w.Body.String())
	}

	stopped := sandboxschema.Sandbox{Name: "sb-stopped", ProjectID: "media", ProjectOwner: "alice", Status: "stopped"}
	if err := db.Create(&stopped).Error; err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/"+utoa(stopped.ID)+"/vnc", nil))
	if w.Code != http.StatusGone {
		t.Fatalf("stopped desktop: %d %s", w.Code, w.Body.String())
	}
}
