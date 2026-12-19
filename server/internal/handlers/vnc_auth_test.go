package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/sandboxops/resident"

	"github.com/cocofhu/grasp/internal/artifact"

	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"

	"github.com/cocofhu/grasp/internal/authtest"
	"github.com/cocofhu/grasp/internal/browser"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/identity"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/mcp"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"

	"github.com/gin-gonic/gin"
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
	mgr := sandbox.NewManager(fg.Client(), sandbox.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	skills := agentcatalogtest.New(t.TempDir())
	hostMCP := mcp.NewHost(mcp.NewArtifactStore(artifact.New(db, 0).API()))
	sbx := resident.New(db, mgr, skills, hostMCP, resident.Options{Max: 2, IdleTTL: time.Minute}, ledgertest.Writer(db))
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
