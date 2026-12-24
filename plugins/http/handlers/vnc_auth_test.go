package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent-loop/browser"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
)

func TestSandboxVNCRequiresSessionWhenAuthEnabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/vnc-auth.db")
	if err != nil {
		t.Fatal(err)
	}
	authtest.SeedAccount(t, db, "admin", "fixture-password", false)
	authSvc := auth.NewHTTP(identity.NewAuth(db, nil).Ports)
	fg := sandboxtest.New(t)
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	skills := agentcatalogtest.New(t.TempDir())
	hostMCP := mcptest.NewHost(artifacttest.New(t, db, 0).API())
	sbx := resident.New(sandboxtest.ResidentStores(db), mgr, skills, hostMCP, resident.Options{Max: 2, IdleTTL: time.Minute}, ledgertest.Writer(db))
	bsvc := browser.New(&nopSandboxExec{}, browser.Config{})

	h := &Handlers{Browser: bsvc, Sbx: sbx, Auth: authSvc}
	r := gin.New()
	r.GET("/ws/sandboxes/:sandboxId/vnc", h.SandboxVNC)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ws/sandboxes/1/vnc", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("want 401 got %d %s", w.Code, w.Body.String())
	}
}
